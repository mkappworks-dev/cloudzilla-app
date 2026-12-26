package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrSCIMUnauthorized       = errors.New("the SCIM token is missing, unknown or expired")
	ErrSCIMNeedsSAML          = errors.New("SCIM needs SAML sign-in to be on")
	ErrTooManySCIMTokens      = store.ErrTooManySCIMTokens
	ErrSCIMTokenInput         = errors.New("the token needs a name of at most 100 characters and an expiry in the future")
	ErrSCIMNoNameID           = store.ErrSCIMNoNameID
	ErrSCIMIdentityTaken      = store.ErrSCIMIdentityTaken
	ErrSCIMSuperadminsChanged = store.ErrSCIMSuperadminsChanged
	ErrSCIMInvalidField       = errors.New("the SAML NameID comes from userName or externalId")
)

const (
	maxSCIMTokenName = 100
	// Writing it on every request would make each read of a sync a write.
	scimTokenTouchEvery = time.Minute
)

// SCIMService lets the identity provider manage accounts over SCIM 2.0. Admin methods expect a superadmin whose identity
// the caller has confirmed.
type SCIMService struct {
	store   *store.SCIMStore
	sso     *store.SSOStore
	users   *store.UserStore
	user    *UserService
	audit   *AuditService
	notices *EmailService
	groups  *GroupSyncService
	baseURL string
}

func NewSCIMService(s *store.SCIMStore, sso *store.SSOStore, users *store.UserStore, user *UserService, audit *AuditService, baseURL string) *SCIMService {
	return &SCIMService{store: s, sso: sso, users: users, user: user, audit: audit, baseURL: strings.TrimRight(baseURL, "/")}
}

func (s *SCIMService) WithSecurityNotices(e *EmailService) *SCIMService {
	s.notices = e
	return s
}

func (s *SCIMService) WithGroups(g *GroupSyncService) *SCIMService {
	s.groups = g
	return s
}

func (s *SCIMService) BaseURL() string { return s.baseURL + "/api/scim/v2" }

func (s *SCIMService) config(ctx context.Context) (*model.SSOConfig, error) {
	cfg, err := s.sso.GetByProvider(ctx, model.SSOProviderSCIM)
	if errors.Is(err, sql.ErrNoRows) {
		return &model.SSOConfig{Provider: model.SSOProviderSCIM, Config: map[string]string{}}, nil
	}
	return cfg, err
}

func (s *SCIMService) Enabled(ctx context.Context) (bool, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return false, err
	}
	return cfg.Enabled, nil
}

type SCIMSettings struct {
	Enabled     bool
	SAMLEnabled bool
	NameIDField string
	Tokens      []model.SCIMToken
	// Superadmins are the provisioned ones, whose sign-in a change of NameIDField moves.
	Superadmins []model.SCIMUser
	Accounts    int
	Conflicts   []model.SCIMConflict
}

func (s *SCIMSettings) LastRequest() *time.Time {
	var last *time.Time
	for _, t := range s.Tokens {
		if t.LastUsedAt != nil && (last == nil || t.LastUsedAt.After(*last)) {
			last = t.LastUsedAt
		}
	}
	return last
}

func (s *SCIMService) Settings(ctx context.Context) (*SCIMSettings, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	out := &SCIMSettings{Enabled: cfg.Enabled, NameIDField: model.SCIMNameIDField(cfg.Config)}
	if out.SAMLEnabled, err = s.samlEnabled(ctx); err != nil {
		return nil, err
	}
	if out.Tokens, err = s.store.ListTokens(ctx); err != nil {
		return nil, err
	}
	if out.Superadmins, err = s.store.ListSuperadmins(ctx); err != nil {
		return nil, err
	}
	if out.Accounts, err = s.store.CountUsers(ctx); err != nil {
		return nil, err
	}
	if out.Conflicts, err = s.store.ListConflicts(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *SCIMService) samlEnabled(ctx context.Context) (bool, error) {
	saml, err := s.sso.GetByProvider(ctx, "saml")
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && saml.Enabled, err
}

func (s *SCIMService) SetEnabled(ctx context.Context, enabled bool) error {
	if enabled {
		saml, err := s.samlEnabled(ctx)
		if err != nil {
			return err
		}
		if !saml {
			return ErrSCIMNeedsSAML
		}
	}
	return s.store.SetEnabled(ctx, enabled)
}

func (s *SCIMService) SetNameIDField(ctx context.Context, field, seenSuperadmins string) error {
	if field != model.SCIMNameIDUserName && field != model.SCIMNameIDExternalID {
		return ErrSCIMInvalidField
	}
	return s.store.SetNameIDField(ctx, field, seenSuperadmins)
}

// CreateToken returns the raw token, which is stored only as a hash.
func (s *SCIMService) CreateToken(ctx context.Context, adminID int64, name string, expiresAt *time.Time) (string, *model.SCIMToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxSCIMTokenName || (expiresAt != nil && !expiresAt.After(time.Now())) {
		return "", nil, ErrSCIMTokenInput
	}
	secret, err := randomHex(32)
	if err != nil {
		return "", nil, err
	}
	raw := model.SCIMTokenPrefix + secret
	t, err := s.store.CreateToken(ctx, name, sha256HexOf(raw), adminID, expiresAt)
	if err != nil {
		return "", nil, err
	}
	return raw, t, nil
}

func (s *SCIMService) ListTokens(ctx context.Context) ([]model.SCIMToken, error) {
	return s.store.ListTokens(ctx)
}

func (s *SCIMService) DeleteToken(ctx context.Context, id int64) (string, error) {
	return s.store.DeleteToken(ctx, id)
}

func (s *SCIMService) VerifyToken(ctx context.Context, raw string) (*model.SCIMToken, error) {
	if !strings.HasPrefix(raw, model.SCIMTokenPrefix) {
		return nil, ErrSCIMUnauthorized
	}
	t, err := s.store.GetToken(ctx, sha256HexOf(raw))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSCIMUnauthorized
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if t.Expired(now) {
		return nil, ErrSCIMUnauthorized
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > scimTokenTouchEvery {
		if err := s.store.TouchToken(ctx, t.ID); err != nil {
			slog.Warn("scim token last use", "token_id", t.ID, "error", err)
		}
	}
	return t, nil
}
