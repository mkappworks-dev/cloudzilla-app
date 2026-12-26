package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrScopeRequired = errors.New("at least one scope is required")

type AccessTokenService struct {
	tokens  *store.AccessTokenStore
	users   *store.UserStore
	targets *adminTargets
}

func NewAccessTokenService(tokens *store.AccessTokenStore, users *store.UserStore) *AccessTokenService {
	return &AccessTokenService{tokens: tokens, users: users}
}

// MaxAdminTokenLifetime bounds a repo:admin token, which skips confirmation
// prompts, so a leaked one stops working on its own.
const MaxAdminTokenLifetime = 90 * 24 * time.Hour

var ErrAdminTokenNoExpiry = errors.New("a repo:admin token must expire within 90 days")

const MaxAuditTokenLifetime = 366 * 24 * time.Hour

var (
	ErrAuditTokenNoExpiry   = errors.New("an audit:read token must expire within a year")
	ErrAuditTokenSuperadmin = errors.New("only a superadmin can create an audit:read token")
)

func CheckNewToken(scopes []string, expiresAt *time.Time, signingKey string) ([]string, string, error) {
	scopes, err := validateTokenScopes(scopes)
	if err != nil {
		return nil, "", err
	}
	if len(scopes) == 0 {
		return nil, "", ErrScopeRequired
	}
	admin := slices.Contains(scopes, model.ScopeRepoAdmin)
	if admin && (expiresAt == nil || expiresAt.After(time.Now().Add(MaxAdminTokenLifetime))) {
		return nil, "", ErrAdminTokenNoExpiry
	}
	if slices.Contains(scopes, model.ScopeAuditRead) && (expiresAt == nil || expiresAt.After(time.Now().Add(MaxAuditTokenLifetime))) {
		return nil, "", ErrAuditTokenNoExpiry
	}
	if strings.TrimSpace(signingKey) == "" {
		if admin {
			return nil, "", ErrAdminTokenNeedsKey
		}
		return scopes, "", nil
	}
	key, err := parseSigningKey(signingKey)
	if err != nil {
		return nil, "", err
	}
	return scopes, key, nil
}

// Unlike validateScopes, this accepts repo:admin, which only a personal access token may hold.
func validateTokenScopes(requested []string) ([]string, error) {
	var scopes []string
	for _, sc := range requested {
		if !model.IsTokenScope(sc) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidScope, sc)
		}
		if !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return scopes, nil
}

func (s *AccessTokenService) Generate(ctx context.Context, userID int64, name string, scopes []string, expiresAt *time.Time) (string, *model.AccessToken, error) {
	return s.GenerateWithKey(ctx, userID, name, scopes, expiresAt, "")
}

func (s *AccessTokenService) GenerateWithKey(ctx context.Context, userID int64, name string, scopes []string, expiresAt *time.Time, signingKey string) (string, *model.AccessToken, error) {
	return s.Create(ctx, userID, NewToken{Name: name, Scopes: scopes, ExpiresAt: expiresAt, SigningKey: signingKey})
}

type NewToken struct {
	Name       string
	Scopes     []string
	ExpiresAt  *time.Time
	SigningKey string
	// Targets limit a repo:admin token to these repositories ("owner/repo") and
	// organizations ("org"), and are required for one.
	Targets []string
	// TargetIDs is filled by Check; callers leave it empty.
	TargetIDs []int64
}

func (s *AccessTokenService) WithAdminTargets(repos *RepoService, orgs *OrgService) *AccessTokenService {
	s.targets = &adminTargets{repos: repos, orgs: orgs}
	return s
}

// Check returns t normalized. Callers run it before asking for the password, so a typo doesn't spend a confirmation
// attempt.
func (s *AccessTokenService) Check(ctx context.Context, userID int64, t NewToken) (NewToken, error) {
	scopes, key, err := CheckNewToken(t.Scopes, t.ExpiresAt, t.SigningKey)
	if err != nil {
		return NewToken{}, err
	}
	t.Scopes, t.SigningKey = scopes, key
	if slices.Contains(scopes, model.ScopeAuditRead) {
		st, err := s.users.SessionState(ctx, userID)
		if err != nil {
			return NewToken{}, err
		}
		if !st.IsSuperadmin {
			return NewToken{}, ErrAuditTokenSuperadmin
		}
	}
	var targets []string
	for _, target := range t.Targets {
		if strings.TrimSpace(target) != "" {
			targets = append(targets, target)
		}
	}
	if !slices.Contains(scopes, model.ScopeRepoAdmin) {
		if len(targets) > 0 {
			return NewToken{}, ErrTokenTarget
		}
		t.Targets, t.TargetIDs = nil, nil
		return t, nil
	}
	if len(targets) == 0 || s.targets == nil {
		return NewToken{}, ErrAdminTokenNeedsTargets
	}
	if len(targets) > maxTokenTargets {
		return NewToken{}, fmt.Errorf("%w: at most %d", ErrTokenTarget, maxTokenTargets)
	}
	t.Targets, t.TargetIDs = nil, nil
	for _, target := range targets {
		c, id, err := s.targets.canonical(ctx, userID, target)
		if err != nil {
			return NewToken{}, err
		}
		if !slices.Contains(t.Targets, c) {
			t.Targets = append(t.Targets, c)
			t.TargetIDs = append(t.TargetIDs, id)
		}
	}
	return t, nil
}

func newToken(userID int64, nt NewToken) (string, *model.AccessToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("generate token bytes: %w", err)
	}
	rawHex := "czp_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(rawHex))
	return rawHex, &model.AccessToken{
		UserID:     userID,
		Name:       nt.Name,
		TokenHash:  hex.EncodeToString(sum[:]),
		LastEight:  rawHex[len(rawHex)-8:],
		Scopes:     nt.Scopes,
		ExpiresAt:  nt.ExpiresAt,
		SigningKey: nt.SigningKey,
		Targets:    nt.Targets,
		TargetIDs:  nt.TargetIDs,
	}, nil
}

func (s *AccessTokenService) Create(ctx context.Context, userID int64, nt NewToken) (string, *model.AccessToken, error) {
	nt, err := s.Check(ctx, userID, nt)
	if err != nil {
		return "", nil, err
	}
	rawHex, t, err := newToken(userID, nt)
	if err != nil {
		return "", nil, err
	}
	if err := s.tokens.Create(ctx, t); err != nil {
		return "", nil, err
	}
	return rawHex, t, nil
}

func (s *AccessTokenService) Validate(ctx context.Context, rawToken string) (*model.AccessToken, *model.User, error) {
	if !strings.HasPrefix(rawToken, "czp_") {
		return nil, nil, errors.New("not a PAT")
	}
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])

	t, err := s.tokens.GetByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, errors.New("token not found")
		}
		return nil, nil, err
	}
	if t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt) {
		return nil, nil, errors.New("token expired")
	}
	user, err := s.users.GetByID(ctx, t.UserID)
	if err != nil {
		return nil, nil, fmt.Errorf("token user lookup: %w", err)
	}
	if user.Suspended() {
		return nil, nil, ErrAccountSuspended
	}
	if err := s.voidStaleTargets(ctx, t); err != nil {
		return nil, nil, err
	}
	return t, user, nil
}

// voidStaleTargets rewrites a target whose name no longer belongs to what the
// token was made for. It becomes "target/", which matches nothing, because a
// token left with no targets is unlimited.
func (s *AccessTokenService) voidStaleTargets(ctx context.Context, t *model.AccessToken) error {
	for i, target := range t.Targets {
		id, err := s.tokens.TargetID(ctx, target)
		if err != nil {
			return err
		}
		if id == 0 || i >= len(t.TargetIDs) || id != t.TargetIDs[i] {
			t.Targets[i] = target + "/"
		}
	}
	return nil
}

func (s *AccessTokenService) UpdateLastUsed(ctx context.Context, tokenID int64) error {
	return s.tokens.UpdateLastUsed(ctx, tokenID)
}

func (s *AccessTokenService) List(ctx context.Context, userID int64) ([]model.AccessToken, error) {
	return s.tokens.ListByUser(ctx, userID)
}

func (s *AccessTokenService) Delete(ctx context.Context, tokenID, userID int64) error {
	return s.tokens.Delete(ctx, tokenID, userID)
}
