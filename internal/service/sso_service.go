package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// SSOService handles LDAP and SAML authentication flows.
// SSOService manages LDAP and SAML SSO authentication flows.
type SSOService struct {
	store       *store.SSOStore
	users       *store.UserStore
	cfg         config.AuthConfig
	siteSetting *SiteSettingService
	audit       *AuditService
	// importCfg decides whether a SAML metadata fetch may reach local networks, as for imports.
	importCfg config.ImportConfig
	// secrets seals the SAML encryption key and the LDAP sync password; nil when security.secret_key is unset.
	secrets *secretbox.Box
	// now is nil outside tests, which pin it to replay a captured IdP response
	// whose assertion is valid for only seconds.
	now func() time.Time
	// requestID is nil outside tests, for the same captured response: its
	// InResponseTo names a request no instance can have signed.
	requestID func(id string) (time.Time, error)
}

// NewSSOService creates a new SSOService.
// NewSSOService creates an SSOService with the given stores, auth config, and site settings.
func NewSSOService(s *store.SSOStore, users *store.UserStore, cfg config.AuthConfig, siteSetting *SiteSettingService) *SSOService {
	return &SSOService{store: s, users: users, cfg: cfg, siteSetting: siteSetting}
}

// WithSecrets gives the service the box that seals SAML encryption keys.
func (s *SSOService) WithSecrets(box *secretbox.Box) *SSOService {
	s.secrets = box
	return s
}

// WithAudit records the role changes LDAP group mapping makes.
func (s *SSOService) WithAudit(a *AuditService) *SSOService {
	s.audit = a
	return s
}

// WithImportConfig applies import.allow_local_networks to the SAML metadata fetch.
func (s *SSOService) WithImportConfig(cfg config.ImportConfig) *SSOService {
	s.importCfg = cfg
	return s
}

func (s *SSOService) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// GetConfig returns the SSOConfig for the given provider.
// Returns nil (no error) if no config has been saved yet.
func (s *SSOService) GetConfig(ctx context.Context, provider string) (*model.SSOConfig, error) {
	cfg, err := s.store.GetByProvider(ctx, provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return cfg, err
}

// ListConfigs returns all stored SSO configs.
func (s *SSOService) ListConfigs(ctx context.Context) ([]*model.SSOConfig, error) {
	return s.store.ListAll(ctx)
}

// ErrSSOIncomplete refuses to leave a provider on without a setting its sign-in
// needs: turning it on before they're saved, or clearing one while it's on.
var ErrSSOIncomplete = errors.New("sso provider lacks a setting sign-in needs")

// SetConfig replaces a provider's settings and state outright, unchecked; the
// admin pages go through SaveSettings and SetEnabled, which keep ErrSSOIncomplete's rule.
func (s *SSOService) SetConfig(ctx context.Context, provider string, config map[string]string, enabled bool) error {
	if provider != "ldap" && provider != "saml" {
		return fmt.Errorf("unknown sso provider: %s", provider)
	}
	return s.store.Upsert(ctx, provider, config, enabled)
}

// SaveSettings replaces a provider's settings and keeps it on or off as it was.
// For LDAP, config's sync_password is the password as typed; see prepareLDAPSettings.
func (s *SSOService) SaveSettings(ctx context.Context, provider string, config map[string]string) error {
	if provider != "ldap" && provider != "saml" {
		return fmt.Errorf("unknown sso provider: %s", provider)
	}
	cur, err := s.GetConfig(ctx, provider)
	if err != nil {
		return err
	}
	if !model.SSOSettingsReady(provider, config) && cur != nil && cur.Enabled {
		return ErrSSOIncomplete
	}
	var prev map[string]string
	if cur != nil {
		prev = cur.Config
	}
	prepare := s.prepareSAMLSettings
	if provider == "ldap" {
		prepare = s.prepareLDAPSettings
	}
	if err := prepare(config, prev); err != nil {
		return err
	}
	return s.store.SaveConfig(ctx, provider, config)
}

// SetEnabled turns a provider on or off and leaves its settings alone.
func (s *SSOService) SetEnabled(ctx context.Context, provider string, enabled bool) error {
	if provider != "ldap" && provider != "saml" {
		return fmt.Errorf("unknown sso provider: %s", provider)
	}
	cfg, err := s.GetConfig(ctx, provider)
	if err != nil {
		return err
	}
	if enabled && !cfg.Ready() {
		return ErrSSOIncomplete
	}
	if cfg == nil {
		return nil
	}
	return s.store.SetEnabled(ctx, provider, enabled)
}

// ProviderEnabled reports whether provider ("ldap" or "saml") is configured and on.
func (s *SSOService) ProviderEnabled(ctx context.Context, provider string) bool {
	cfg, err := s.store.GetByProvider(ctx, provider)
	return err == nil && cfg.Enabled
}
