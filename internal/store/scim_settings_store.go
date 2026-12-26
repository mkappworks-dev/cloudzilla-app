package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// SetEnabled leaves the other settings as they are, so it can't undo a change of nameid_field made meanwhile.
func (s *SCIMStore) SetEnabled(ctx context.Context, enabled bool) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sso_configs (provider, config, enabled, updated_at) VALUES ($1, '{}', $2, NOW())
		 ON CONFLICT (provider) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = NOW()`, model.SSOProviderSCIM, enabled); err != nil {
		return fmt.Errorf("scim set enabled: %w", err)
	}
	return nil
}

func (s *SCIMStore) SetNameIDField(ctx context.Context, field string) error {
	return s.inTx(ctx, "scim nameid field", func(tx *sql.Tx) error {
		// Writing the row locks it, which holds off scimNameID until every account is relinked.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sso_configs (provider, config, enabled, updated_at) VALUES ($1, jsonb_build_object($2::text, $3::text), FALSE, NOW())
			 ON CONFLICT (provider) DO UPDATE SET config = sso_configs.config || EXCLUDED.config, updated_at = NOW()`,
			model.SSOProviderSCIM, model.SCIMKeyNameIDField, field); err != nil {
			return fmt.Errorf("scim nameid field: %w", err)
		}
		column := `idp_username`
		if field == model.SCIMNameIDExternalID {
			column = `external_id`
		}
		var missing bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM scim_users WHERE `+column+` = '')`).Scan(&missing); err != nil {
			return fmt.Errorf("scim nameid field: %w", err)
		}
		if missing {
			return ErrSCIMNoNameID
		}
		// Cleared first: one person's new value may be another's old one, and the unique index can't wait for the commit.
		for _, q := range []string{
			`UPDATE users SET sso_id = NULL WHERE id IN (SELECT user_id FROM scim_users)`,
			`UPDATE users u SET sso_provider = 'saml', sso_id = s.` + column + `, updated_at = NOW() FROM scim_users s WHERE s.user_id = u.id`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return scimWriteError("scim nameid field", err)
			}
		}
		return nil
	})
}
