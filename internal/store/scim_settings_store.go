package store

import (
	"context"
	"database/sql"
	"errors"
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

var ErrSCIMSuperadminsChanged = errors.New("a superadmin's identity changed since it was shown")

func (s *SCIMStore) ListSuperadmins(ctx context.Context) ([]model.SCIMUser, error) {
	return listSCIMSuperadmins(ctx, s.db, "")
}

func listSCIMSuperadmins(ctx context.Context, db querier, lock string) ([]model.SCIMUser, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+scimUserColumns+scimUserFrom+`WHERE u.is_superadmin ORDER BY u.id `+lock)
	if err != nil {
		return nil, fmt.Errorf("scim superadmins: %w", err)
	}
	defer rows.Close()
	var out []model.SCIMUser
	for rows.Next() {
		u, err := scanSCIMUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scim superadmins: %w", err)
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// SetNameIDField relinks every provisioned account to the other field, or changes nothing. seen is
// model.SCIMIdentitiesSeen of the superadmins the admin was shown: SCIM alone chose the values they'd sign in with.
func (s *SCIMStore) SetNameIDField(ctx context.Context, field, seen string) error {
	return s.inTx(ctx, "scim nameid field", func(tx *sql.Tx) error {
		// Writing the row locks it, which holds off scimNameID until every account is relinked.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sso_configs (provider, config, enabled, updated_at) VALUES ($1, jsonb_build_object($2::text, $3::text), FALSE, NOW())
			 ON CONFLICT (provider) DO UPDATE SET config = sso_configs.config || EXCLUDED.config, updated_at = NOW()`,
			model.SSOProviderSCIM, model.SCIMKeyNameIDField, field); err != nil {
			return fmt.Errorf("scim nameid field: %w", err)
		}
		superadmins, err := listSCIMSuperadmins(ctx, tx, "FOR UPDATE OF u")
		if err != nil {
			return err
		}
		if model.SCIMIdentitiesSeen(superadmins) != seen {
			return ErrSCIMSuperadminsChanged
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
