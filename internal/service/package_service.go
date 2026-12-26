package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrPackageQuota = errors.New("package quota reached")

type PackageQuotaError struct {
	Used  int64
	Limit int64
}

func (e *PackageQuotaError) Error() string {
	return fmt.Sprintf("package storage quota reached (%s of %s)", FormatBytes(e.Used), FormatBytes(e.Limit))
}

func (e *PackageQuotaError) Is(target error) bool { return target == ErrPackageQuota }

type PackageService struct {
	packages *store.PackageStore
	users    *store.UserStore
	repos    *RepoService
	orgs     *OrgService
	quota    config.QuotaConfig
	limits   config.PackagesConfig
	backend  storage.Backend
}

func NewPackageService(packages *store.PackageStore, users *store.UserStore, quota config.QuotaConfig) *PackageService {
	return &PackageService{packages: packages, users: users, quota: quota}
}

func (s *PackageService) Usage(ctx context.Context, o QuotaOwner) (int64, error) {
	return s.packages.OwnerUsage(ctx, o.UserID, o.OrgID)
}

func (s *PackageService) limit(ctx context.Context, o QuotaOwner) (int64, error) {
	if o.OrgID != 0 {
		return s.quota.Org.PackageBytes, nil
	}
	if s.quota.User.PackageBytes <= 0 {
		return 0, nil
	}
	u, err := s.users.GetByID(ctx, o.UserID)
	if err != nil {
		return 0, fmt.Errorf("load quota owner: %w", err)
	}
	if u.IsSuperadmin {
		return 0, nil
	}
	return s.quota.User.PackageBytes, nil
}

// It checks and the caller commits afterwards, so uploads racing each other can overshoot by as many as run at once.
func (s *PackageService) CheckQuota(ctx context.Context, o QuotaOwner, adding int64) error {
	limit, err := s.limit(ctx, o)
	if err != nil || limit <= 0 {
		return err
	}
	used, err := s.Usage(ctx, o)
	if err != nil {
		return err
	}
	if used+adding > limit {
		return &PackageQuotaError{Used: used, Limit: limit}
	}
	return nil
}

func (s *PackageService) WithLimits(c config.PackagesConfig) *PackageService {
	s.limits = c
	return s
}

func (s *PackageService) WithBackend(b storage.Backend) *PackageService {
	s.backend = b
	return s
}

func (s *PackageService) MaxFileBytes() int64 { return s.limits.MaxFileBytes }

var (
	ErrPackageName       = errors.New("invalid package name, version or filename")
	ErrPackageNameTaken  = errors.New("package name is linked to another repository")
	ErrPackageFileExists = errors.New("package file already exists")
	ErrPackageFileTooBig = errors.New("package file is too large")
	ErrPackageNotFound   = errors.New("package not found")

	errPackageFileMismatch = errors.New("package file doesn't match its digest or size")
)

var genericSegment = regexp.MustCompile(`^[A-Za-z0-9._-]{1,255}$`)

// It never cleans: a name that needs cleaning is refused, so what is stored is what the caller typed.
func ValidGenericSegment(s string) bool {
	return genericSegment.MatchString(s) && s != "." && s != ".."
}

// Spools body to a temp file because S3 needs the length before the first byte. The object is put before the row, so a
// row never names a missing object. The caller has checked that uploaderID may write repo.
func (s *PackageService) UploadGenericFile(ctx context.Context, repo *model.Repository, uploaderID int64, name, version, filename string, body io.Reader) (*model.PackageFile, error) {
	return s.addGenericFile(ctx, repo, genericFile{name: name, version: version, filename: filename, uploaderID: uploaderID, size: -1},
		func() (io.ReadCloser, error) { return io.NopCloser(body), nil })
}

type genericFile struct {
	name, version, filename string
	uploaderID              int64
	// The rest is what an import's source says. size is -1 and the others are empty when it is unknown.
	size                    int64
	sha256                  string
	created, versionCreated time.Time
}

// addGenericFile calls open only when the file may be stored.
func (s *PackageService) addGenericFile(ctx context.Context, repo *model.Repository, in genericFile, open func() (io.ReadCloser, error)) (*model.PackageFile, error) {
	name, version, filename := in.name, in.version, in.filename
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	if !ValidGenericSegment(name) || !ValidGenericSegment(version) || !ValidGenericSegment(filename) {
		return nil, ErrPackageName
	}
	owner := RepoQuotaOwner(repo)
	if linked, err := s.packages.GenericRepoID(ctx, owner.UserID, owner.OrgID, name); err == nil && linked != repo.ID {
		return nil, ErrPackageNameTaken
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if exists, err := s.packages.GenericFileExists(ctx, repo.ID, name, version, filename); err != nil {
		return nil, err
	} else if exists {
		return nil, ErrPackageFileExists
	}

	allowed := s.limits.MaxFileBytes
	var quotaErr *PackageQuotaError
	if limit, err := s.limit(ctx, owner); err != nil {
		return nil, err
	} else if limit > 0 {
		used, err := s.Usage(ctx, owner)
		if err != nil {
			return nil, err
		}
		if room := max(limit-used, 0); room < allowed {
			allowed, quotaErr = room, &PackageQuotaError{Used: used, Limit: limit}
		}
	}
	tooBig := func() error {
		if quotaErr != nil {
			return quotaErr
		}
		return ErrPackageFileTooBig
	}
	if in.size > s.limits.MaxFileBytes {
		return nil, ErrPackageFileTooBig
	}
	if in.size > allowed {
		return nil, tooBig()
	}
	body, err := open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()

	tmp, err := os.CreateTemp("", "cz-package-file-*")
	if err != nil {
		return nil, fmt.Errorf("package file spool: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(body, allowed+1))
	if err != nil {
		return nil, fmt.Errorf("package file spool: %w", err)
	}
	if n > allowed {
		return nil, tooBig()
	}
	digest := hex.EncodeToString(sum.Sum(nil))
	if in.size >= 0 && n != in.size || in.sha256 != "" && digest != in.sha256 {
		return nil, errPackageFileMismatch
	}
	// Another upload may have used the room since the check above.
	if err := s.CheckQuota(ctx, owner, n); err != nil {
		return nil, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("package file spool: %w", err)
	}

	f := &model.PackageFile{
		Filename:   filename,
		Size:       n,
		SHA256:     digest,
		StorageKey: fmt.Sprintf("packages/generic/repo/%d/%s.bin", repo.ID, attachment.NewToken()),
		CreatedAt:  in.created,
	}
	if in.uploaderID != 0 {
		f.UploaderID = &in.uploaderID
	}
	if err := s.backend.Put(ctx, f.StorageKey, tmp, n); err != nil {
		return nil, fmt.Errorf("store package file: %w", err)
	}
	err = s.packages.AddGenericFile(ctx, owner.UserID, owner.OrgID, repo.ID, in.uploaderID, name, version, in.versionCreated, f)
	if err != nil {
		s.deleteObject(ctx, f.StorageKey)
		switch {
		case errors.Is(err, store.ErrPackageNameTaken):
			return nil, ErrPackageNameTaken
		case errors.Is(err, store.ErrPackageFileExists):
			return nil, ErrPackageFileExists
		}
		return nil, err
	}
	return f, nil
}

func (s *PackageService) GenericFile(ctx context.Context, repoID int64, name, version, filename string) (*model.PackageFile, error) {
	f, err := s.packages.GenericFile(ctx, repoID, name, version, filename)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPackageNotFound
	}
	return f, err
}

func (s *PackageService) OpenFile(ctx context.Context, f *model.PackageFile) (io.ReadCloser, error) {
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	return s.backend.Get(ctx, f.StorageKey)
}

func (s *PackageService) ListGeneric(ctx context.Context, repoID int64) ([]model.GenericPackageSummary, error) {
	return s.packages.ListGeneric(ctx, repoID)
}

func (s *PackageService) GenericVersions(ctx context.Context, repoID int64, name string) (*model.Package, []model.GenericVersionFiles, error) {
	p, v, err := s.packages.GenericVersions(ctx, repoID, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrPackageNotFound
	}
	return p, v, err
}

// DeleteGenericFile removes the row first, then the object, so a row never names a missing object.
func (s *PackageService) DeleteGenericFile(ctx context.Context, repoID int64, name, version, filename string) error {
	key, err := s.packages.DeleteGenericFile(ctx, repoID, name, version, filename)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPackageNotFound
	}
	if err != nil {
		return err
	}
	s.deleteObject(ctx, key)
	return nil
}

func (s *PackageService) DeleteGenericVersion(ctx context.Context, repoID int64, name, version string) error {
	keys, err := s.packages.DeleteGenericVersion(ctx, repoID, name, version)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPackageNotFound
	}
	if err != nil {
		return err
	}
	for _, k := range keys {
		s.deleteObject(ctx, k)
	}
	return nil
}

func (s *PackageService) deleteObject(ctx context.Context, key string) {
	if s.backend == nil {
		return
	}
	if err := s.backend.Delete(context.WithoutCancel(ctx), key); err != nil {
		slog.Warn("package file: delete object failed; leaving an orphan", "key", key, "error", err)
	}
}

// Returns -1 when o has no package quota.
func (s *PackageService) Headroom(ctx context.Context, o QuotaOwner) (int64, error) {
	limit, err := s.limit(ctx, o)
	if err != nil || limit <= 0 {
		return -1, err
	}
	used, err := s.Usage(ctx, o)
	if err != nil {
		return 0, err
	}
	return max(limit-used, 0), nil
}

// GenericKeysByRepo must run before RepoService.PurgeExpired: the purge cascades to the file rows.
func (s *PackageService) GenericKeysByRepo(ctx context.Context, cutoff time.Time) (map[int64][]string, error) {
	return s.packages.GenericKeysByRepo(ctx, cutoff)
}

// GenericKeysOfOwner must run before the account is deleted: the cascade drops the file rows.
func (s *PackageService) GenericKeysOfOwner(ctx context.Context, o QuotaOwner) ([]string, error) {
	return s.packages.GenericKeysOfOwner(ctx, o.UserID, o.OrgID)
}

// Call after the database change commits. A failed delete leaves an orphan object, which is safe to remove by hand.
func (s *PackageService) DeleteObjects(ctx context.Context, keys []string) {
	if s.backend == nil {
		return
	}
	for _, k := range keys {
		s.deleteObject(ctx, k)
	}
}
