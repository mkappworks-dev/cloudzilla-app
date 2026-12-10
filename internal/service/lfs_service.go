package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	LFSDownload = "download"
	LFSUpload   = "upload"

	// LFSMaxBatch is the most objects one batch request may name; git-lfs sends 100.
	LFSMaxBatch = 1000
	// LFSTokenTTL has to cover the largest upload a batch's token is used for.
	LFSTokenTTL = time.Hour

	lfsKeyPurpose = "cloudzilla-lfs-token"
	lfsTokenType  = "lfs"
)

var (
	ErrLFSToken           = errors.New("invalid LFS token")
	ErrLFSUnauthenticated = errors.New("authentication required")
	ErrLFSNotFound        = errors.New("repository or object not found")
	ErrLFSForbidden       = errors.New("write access to this repository is required")
	ErrLFSObjectTooLarge  = errors.New("object is larger than the server allows")
	ErrLFSDigest          = errors.New("the uploaded content does not match its oid")
)

var lfsOID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidLFSOID reports whether oid is a lowercase sha256, the only hash LFS uses here.
func ValidLFSOID(oid string) bool { return lfsOID.MatchString(oid) }

// LFSPrincipal is who an LFS request acts as. The zero value is anonymous.
type LFSPrincipal struct {
	UserID      int64
	DeployKeyID int64
}

// LFSClaims is what a verified action or SSH token carries.
type LFSClaims struct {
	RepoID    int64
	Operation string
	Principal LFSPrincipal
}

type lfsJWTClaims struct {
	jwt.RegisteredClaims
	Type      string `json:"typ"`
	Repo      int64  `json:"repo"`
	Operation string `json:"op"`
	User      int64  `json:"uid,omitempty"`
	DeployKey int64  `json:"dk,omitempty"`
}

// LFSObject is one object a batch request names.
type LFSObject struct {
	OID  string `json:"oid"`
	Size int64  `json:"size"`
}

// LFSBatchResult is the verdict on one object. Code 0 with Transfer false means the repository already has it.
type LFSBatchResult struct {
	LFSObject
	Transfer bool
	Code     int
	Message  string
}

// LFSService serves Git LFS objects from the storage Backend.
type LFSService struct {
	lfs        *store.LFSStore
	repos      *RepoService
	users      *store.UserStore
	deployKeys *store.DeployKeyStore
	cfg        config.LFSConfig
	backend    storage.Backend
	quota      *QuotaService
	key        []byte
	baseURL    string
	now        func() time.Time
}

func NewLFSService(lfs *store.LFSStore, repos *RepoService, users *store.UserStore, deployKeys *store.DeployKeyStore,
	cfg config.LFSConfig, jwtSecret, baseURL string) *LFSService {
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte(lfsKeyPurpose))
	return &LFSService{
		lfs: lfs, repos: repos, users: users, deployKeys: deployKeys, cfg: cfg,
		key: mac.Sum(nil), baseURL: strings.TrimRight(baseURL, "/"), now: time.Now,
	}
}

// WithBackend must be called before the first transfer.
func (s *LFSService) WithBackend(b storage.Backend) *LFSService {
	s.backend = b
	return s
}

func (s *LFSService) WithQuota(q *QuotaService) *LFSService {
	s.quota = q
	return s
}

func (s *LFSService) Enabled() bool { return s.cfg.Enabled }

// Href is the public URL of repo's LFS endpoint, without the /info/lfs suffix.
func (s *LFSService) Href(owner, name string) string {
	return s.baseURL + "/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + ".git"
}

// Authorize reports whether p may do operation on repo. An unreadable repository is ErrLFSNotFound, or
// ErrLFSUnauthenticated to an anonymous caller so the client asks for credentials.
func (s *LFSService) Authorize(ctx context.Context, repo *model.Repository, p LFSPrincipal, operation string) error {
	var canRead, canWrite bool
	switch {
	case p.DeployKeyID != 0:
		key, err := s.deployKeys.GetByID(ctx, p.DeployKeyID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			own := key.RepoID == repo.ID
			canRead = own || !repo.Private
			canWrite = own && !key.ReadOnly
		}
		if repo.OrgID == 0 {
			owner, err := s.users.GetByID(ctx, repo.OwnerID)
			if err != nil {
				return err
			}
			if owner.Suspended() {
				canRead, canWrite = false, false
			}
		}
	case p.UserID != 0:
		user, err := s.users.GetByID(ctx, p.UserID)
		if err != nil {
			return err
		}
		if !user.Suspended() {
			canRead = s.repos.CanRead(ctx, repo, &p.UserID)
			canWrite = s.repos.CanWrite(ctx, repo, p.UserID)
		}
	default:
		canRead = s.repos.CanRead(ctx, repo, nil)
	}
	anonymous := p == LFSPrincipal{}
	switch {
	case !canRead && anonymous:
		return ErrLFSUnauthenticated
	case !canRead:
		return ErrLFSNotFound
	case operation == LFSDownload:
		return nil
	case anonymous:
		return ErrLFSUnauthenticated
	case !canWrite:
		return ErrLFSForbidden
	}
	return CheckContentWritable(repo)
}

// IssueToken signs a token that lets p do operation on repoID for LFSTokenTTL.
func (s *LFSService) IssueToken(repoID int64, operation string, p LFSPrincipal) (string, error) {
	issued := s.now()
	claims := lfsJWTClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(issued),
			ExpiresAt: jwt.NewNumericDate(issued.Add(LFSTokenTTL)),
		},
		Type: lfsTokenType, Repo: repoID, Operation: operation, User: p.UserID, DeployKey: p.DeployKeyID,
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	if err != nil {
		return "", fmt.Errorf("sign lfs token: %w", err)
	}
	return signed, nil
}

// VerifyToken checks a token's signature, type and expiry. Permissions are the caller's to check again.
func (s *LFSService) VerifyToken(raw string) (*LFSClaims, error) {
	var c lfsJWTClaims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithTimeFunc(s.now), jwt.WithExpirationRequired())
	if err != nil || c.Type != lfsTokenType {
		return nil, ErrLFSToken
	}
	return &LFSClaims{RepoID: c.Repo, Operation: c.Operation, Principal: LFSPrincipal{UserID: c.User, DeployKeyID: c.DeployKey}}, nil
}

// RateSubject names the rate-limit bucket of a valid token.
func (s *LFSService) RateSubject(raw string) (string, bool) {
	c, err := s.VerifyToken(raw)
	if err != nil {
		return "", false
	}
	if c.Principal.DeployKeyID != 0 {
		return "key:" + strconv.FormatInt(c.Principal.DeployKeyID, 10) + ":lfs", true
	}
	return "user:" + strconv.FormatInt(c.Principal.UserID, 10) + ":lfs", true
}

// Batch decides, per object, whether it has to be transferred.
func (s *LFSService) Batch(ctx context.Context, repo *model.Repository, operation string, objects []LFSObject) ([]LFSBatchResult, error) {
	oids := make([]string, 0, len(objects))
	for _, o := range objects {
		if ValidLFSOID(o.OID) {
			oids = append(oids, o.OID)
		}
	}
	linked, err := s.lfs.LinkedSizes(ctx, repo.ID, oids)
	if err != nil {
		return nil, err
	}
	out := make([]LFSBatchResult, len(objects))
	adding := map[string]int64{}
	for i, o := range objects {
		res := LFSBatchResult{LFSObject: o}
		size, has := linked[o.OID]
		switch {
		case !ValidLFSOID(o.OID) || o.Size < 0:
			res.Code, res.Message = 422, "invalid object"
		case operation == LFSUpload && !has && o.Size > s.cfg.MaxObjectBytes:
			res.Code, res.Message = 422, fmt.Sprintf("object is larger than %s", FormatBytes(s.cfg.MaxObjectBytes))
		case operation == LFSUpload:
			res.Transfer = !has
			if res.Transfer {
				adding[o.OID] = o.Size
			}
		case !has:
			res.Code, res.Message = 404, "object does not exist"
		default:
			res.Transfer, res.Size = true, size
		}
		out[i] = res
	}
	if err := s.quota.CheckLFS(ctx, RepoQuotaOwner(repo), adding); err != nil {
		return nil, err
	}
	return out, nil
}

// Upload stores body as oid and links it to repo. The bytes are hashed even when the Instance already holds the
// object (ADR 0006).
func (s *LFSService) Upload(ctx context.Context, repo *model.Repository, oid string, body io.Reader) error {
	if s.backend == nil {
		return ErrStorageUnconfigured
	}
	// Spooled because a bad object must never reach the Backend, and S3 needs the length up front.
	spool, err := os.CreateTemp("", "cloudzilla-lfs-*")
	if err != nil {
		return fmt.Errorf("create spool file: %w", err)
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(spool, hash), io.LimitReader(body, s.cfg.MaxObjectBytes+1))
	if err != nil {
		return fmt.Errorf("receive object: %w", err)
	}
	if size > s.cfg.MaxObjectBytes {
		return ErrLFSObjectTooLarge
	}
	if hex.EncodeToString(hash.Sum(nil)) != oid {
		return ErrLFSDigest
	}
	// git-lfs gives up after 30s of silence, so a slow put must finish for its retry to find the object.
	ctx = context.WithoutCancel(ctx)
	// Checked again with the real size: the batch only had the client's word for it.
	if err := s.quota.CheckLFS(ctx, RepoQuotaOwner(repo), map[string]int64{oid: size}); err != nil {
		return err
	}
	return s.store(ctx, repo.ID, oid, spool, size)
}

func (s *LFSService) store(ctx context.Context, repoID int64, oid string, spool *os.File, size int64) error {
	stored, err := s.lfs.LinkStored(ctx, repoID, oid)
	if err != nil {
		return err
	}
	if stored {
		// A row without its object (a database restored without the storage) is repaired by the upload.
		exists, err := s.backend.Exists(ctx, lfsKey(oid))
		if err != nil || exists {
			return err
		}
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind spool file: %w", err)
	}
	if err := s.backend.Put(ctx, lfsKey(oid), spool, size); err != nil {
		return fmt.Errorf("store lfs object: %w", err)
	}
	return s.lfs.InsertAndLink(ctx, repoID, oid, size)
}

// LinkedSize is the size of oid when LFS is on and repoID links it.
func (s *LFSService) LinkedSize(ctx context.Context, repoID int64, oid string) (int64, bool, error) {
	if !s.cfg.Enabled {
		return 0, false, nil
	}
	linked, err := s.lfs.LinkedSizes(ctx, repoID, []string{oid})
	if err != nil {
		return 0, false, err
	}
	size, ok := linked[oid]
	return size, ok, nil
}

// Open streams an object repo links; the caller closes it.
func (s *LFSService) Open(ctx context.Context, repo *model.Repository, oid string) (io.ReadCloser, int64, error) {
	if s.backend == nil {
		return nil, 0, ErrStorageUnconfigured
	}
	linked, err := s.lfs.LinkedSizes(ctx, repo.ID, []string{oid})
	if err != nil {
		return nil, 0, err
	}
	size, ok := linked[oid]
	if !ok {
		return nil, 0, ErrLFSNotFound
	}
	rc, err := s.backend.Get(ctx, lfsKey(oid))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, 0, ErrLFSNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open lfs object: %w", err)
	}
	return rc, size, nil
}

// MergeObjects returns the oids among pointers that headRepoID links, which a merge into base has to link. It refuses
// with a *QuotaError when they would take base's owner past its quota.
func (s *LFSService) MergeObjects(ctx context.Context, base *model.Repository, headRepoID int64, pointers []LFSObject) ([]string, error) {
	oids := make([]string, len(pointers))
	for i, p := range pointers {
		oids[i] = p.OID
	}
	held, err := s.lfs.LinkedSizes(ctx, headRepoID, oids)
	if err != nil {
		return nil, err
	}
	if err := s.quota.CheckLFS(ctx, RepoQuotaOwner(base), held); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(held))
	for oid := range held {
		out = append(out, oid)
	}
	return out, nil
}

// Link gives repoID objects the Instance already stores.
func (s *LFSService) Link(ctx context.Context, repoID int64, oids []string) error {
	for _, oid := range oids {
		if _, err := s.lfs.LinkStored(ctx, repoID, oid); err != nil {
			return err
		}
	}
	return nil
}

func lfsKey(oid string) string { return "lfs/" + oid }
