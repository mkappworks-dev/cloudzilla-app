package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type SSOStore struct{ db *sql.DB }

func NewSSOStore(db *sql.DB) *SSOStore {
	return &SSOStore{db: db}
}

func (s *SSOStore) GetByProvider(ctx context.Context, provider string) (*model.SSOConfig, error) {
	var configRaw []byte
	cfg := &model.SSOConfig{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, provider, config, enabled, created_at, updated_at
		 FROM sso_configs WHERE provider = $1`,
		provider,
	).Scan(&cfg.ID, &cfg.Provider, &configRaw, &cfg.Enabled, &cfg.CreatedAt, &cfg.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("sso get by provider: %w", err)
	}
	cfg.Config = make(map[string]string)
	if len(configRaw) > 0 {
		if err := json.Unmarshal(configRaw, &cfg.Config); err != nil {
			return nil, fmt.Errorf("sso config corrupt for provider %s: %w", cfg.Provider, err)
		}
	}
	return cfg, nil
}

func (s *SSOStore) ListAll(ctx context.Context) ([]*model.SSOConfig, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, provider, config, enabled, created_at, updated_at FROM sso_configs ORDER BY provider`,
	)
	if err != nil {
		return nil, fmt.Errorf("sso list all: %w", err)
	}
	defer rows.Close()

	var result []*model.SSOConfig
	for rows.Next() {
		var configRaw []byte
		cfg := &model.SSOConfig{}
		if err := rows.Scan(&cfg.ID, &cfg.Provider, &configRaw, &cfg.Enabled, &cfg.CreatedAt, &cfg.UpdatedAt); err != nil {
			return nil, fmt.Errorf("sso list all scan: %w", err)
		}
		cfg.Config = make(map[string]string)
		if len(configRaw) > 0 {
			if err := json.Unmarshal(configRaw, &cfg.Config); err != nil {
				return nil, fmt.Errorf("sso config corrupt for provider %s: %w", cfg.Provider, err)
			}
		}
		result = append(result, cfg)
	}
	return result, rows.Err()
}

func (s *SSOStore) Upsert(ctx context.Context, provider string, config map[string]string, enabled bool) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("marshal sso config: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO sso_configs (provider, config, enabled, updated_at)
		 VALUES ($1, $2, $3, NOW())
		 ON CONFLICT (provider) DO UPDATE
		   SET config = EXCLUDED.config, enabled = EXCLUDED.enabled, updated_at = NOW()`,
		provider, string(raw), enabled,
	)
	if err != nil {
		return fmt.Errorf("sso upsert: %w", err)
	}
	return nil
}

func (s *SSOStore) SaveConfig(ctx context.Context, provider string, config map[string]string) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("marshal sso config: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO sso_configs (provider, config, enabled, updated_at)
		 VALUES ($1, $2, false, NOW())
		 ON CONFLICT (provider) DO UPDATE
		   SET config = EXCLUDED.config, updated_at = NOW()`,
		provider, string(raw),
	)
	if err != nil {
		return fmt.Errorf("sso save config: %w", err)
	}
	return nil
}

func (s *SSOStore) SetEnabled(ctx context.Context, provider string, enabled bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sso_configs SET enabled = $2, updated_at = NOW() WHERE provider = $1`,
		provider, enabled,
	)
	if err != nil {
		return fmt.Errorf("sso set enabled: %w", err)
	}
	return nil
}

func (s *SSOStore) GetUserBySSO(ctx context.Context, provider, ssoID string) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE sso_provider = $1 AND sso_id = $2`,
		provider, ssoID,
	), u)
	if err != nil {
		return nil, fmt.Errorf("sso get user: %w", err)
	}
	return u, nil
}

// GetProvisionedUserByNameID ignores case, as SCIM's userName does, for accounts whose NameID is their userName. Only
// ASCII case: lower() folds letters such as the Kelvin sign onto someone else's name.
func (s *SSOStore) GetProvisionedUserByNameID(ctx context.Context, nameID string) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users
		 WHERE sso_provider = $2 AND id = (
		   SELECT user_id FROM scim_users
		    WHERE lower(idp_username) = lower($1) AND lower(idp_username COLLATE "C") = lower($1 COLLATE "C"))
		   AND NOT EXISTS (SELECT 1 FROM sso_configs WHERE provider = $3 AND config->>$4 = $5)`,
		nameID, model.SSOProviderSAML, model.SSOProviderSCIM, model.SCIMKeyNameIDField, model.SCIMNameIDExternalID,
	), u)
	if err != nil {
		return nil, fmt.Errorf("sso get provisioned user: %w", err)
	}
	return u, nil
}

// One statement, so concurrent posts can't both win.
func (s *SSOStore) ClaimSAMLID(ctx context.Context, id string, expiresAt time.Time) (bool, error) {
	// The hour's margin keeps rows past the clock skew the time checks allow.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM saml_used_assertions WHERE expires_at < NOW() - INTERVAL '1 hour'`); err != nil {
		return false, fmt.Errorf("sso prune saml ids: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO saml_used_assertions (assertion_id, expires_at)
		 VALUES ($1, $2)
		 ON CONFLICT (assertion_id) DO NOTHING`,
		id, expiresAt,
	)
	if err != nil {
		return false, fmt.Errorf("sso claim saml id: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("sso claim saml id: %w", err)
	}
	return n == 1, nil
}

func (s *SSOStore) ProvisionSSOUser(ctx context.Context, username, email, ssoProvider, ssoID string) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, bio, avatar_url, sso_provider, sso_id, is_invited, created_at, updated_at)
		 SELECT $1, $2, '', '', '', $3, $4, TRUE, NOW(), NOW() WHERE NOT `+ownerNameTakenCond+`
		 RETURNING `+userColumns,
		username, email, ssoProvider, ssoID,
	), u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUsernameTaken
	}
	if err != nil {
		return nil, fmt.Errorf("sso provision user: %w", err)
	}
	return u, nil
}

func (s *SSOStore) ListAccounts(ctx context.Context, provider string) ([]model.SSOAccount, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, username, sso_id, is_superadmin, suspended_at IS NOT NULL
		 FROM users WHERE sso_provider = $1 AND sso_id IS NOT NULL AND `+notBuiltIn+` ORDER BY id`, provider)
	if err != nil {
		return nil, fmt.Errorf("sso list accounts: %w", err)
	}
	defer rows.Close()
	var out []model.SSOAccount
	for rows.Next() {
		var a model.SSOAccount
		if err := rows.Scan(&a.UserID, &a.Username, &a.SSOID, &a.IsSuperadmin, &a.Suspended); err != nil {
			return nil, fmt.Errorf("sso list accounts: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// The lock lives in a transaction that stays open while fn runs; fn's own writes don't use it.
func (s *SSOStore) TryExclusive(ctx context.Context, name string, fn func(context.Context) error) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("sso lock %s: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var got bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('sso'), hashtext($1))`, name).Scan(&got); err != nil {
		return false, fmt.Errorf("sso lock %s: %w", name, err)
	}
	if !got {
		return false, nil
	}
	return true, fn(ctx)
}
