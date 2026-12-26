package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Suspend records active: false and marks the suspension as SCIM's own, unless an admin had suspended the account already.
func (s *SCIMStore) Suspend(ctx context.Context, userID int64) (bool, error) {
	var changed bool
	err := s.inTx(ctx, "scim user suspend", func(tx *sql.Tx) error {
		if err := keepActiveSuperadmin(ctx, tx, userID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE users SET suspended_at = NOW(), suspended_by_scim = TRUE, session_version = session_version + 1, updated_at = NOW()
			 WHERE id = $1 AND suspended_at IS NULL`, userID)
		if err != nil {
			return fmt.Errorf("scim user suspend: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("scim user suspend: %w", err)
		}
		changed = n == 1
		return setSCIMActive(ctx, tx, userID, false)
	})
	return changed, err
}

func (s *SCIMStore) Unsuspend(ctx context.Context, userID int64) (bool, error) {
	var changed bool
	err := s.inTx(ctx, "scim user unsuspend", func(tx *sql.Tx) error {
		var err error
		if changed, err = liftSCIMSuspension(ctx, tx, userID); err != nil {
			return err
		}
		return setSCIMActive(ctx, tx, userID, true)
	})
	return changed, err
}

func liftSCIMSuspension(ctx context.Context, tx *sql.Tx, userID int64) (bool, error) {
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET suspended_at = NULL, suspended_by_scim = FALSE, updated_at = NOW() WHERE id = $1 AND suspended_by_scim`, userID)
	if err != nil {
		return false, fmt.Errorf("scim user unsuspend: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func setSCIMActive(ctx context.Context, tx *sql.Tx, userID int64, active bool) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE scim_users SET active = $2, updated_at = NOW() WHERE user_id = $1 AND active <> $2`, userID, active); err != nil {
		return fmt.Errorf("scim user active: %w", err)
	}
	return nil
}

// Unlink ends SAML sign-in and SCIM's hold on the account and returns the NameID it had. passwordHash is stored only when
// the account has no password. Memberships that groups gave end with leaveGroups, and are returned; otherwise they stay as
// if added by hand. It is sql.ErrNoRows when the account isn't linked to SAML.
func (s *SCIMStore) Unlink(ctx context.Context, userID int64, passwordHash string, leaveGroups bool) (string, []model.MembershipChange, error) {
	var nameID string
	var left []model.MembershipChange
	err := s.inTx(ctx, "scim unlink", func(tx *sql.Tx) error {
		// Before the organizations, as in SetSAMLGroups. FOR UPDATE would block a sync that holds one of them and adds this
		// person, and the two would deadlock.
		err := tx.QueryRowContext(ctx,
			`SELECT sso_id FROM users WHERE id = $1 AND sso_provider = $2 FOR NO KEY UPDATE`, userID, model.SSOProviderSAML).Scan(&nameID)
		if err != nil {
			return fmt.Errorf("scim unlink: %w", err)
		}
		if left, err = releaseSynced(ctx, tx, userID, leaveGroups); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM scim_users WHERE user_id = $1`,
			`DELETE FROM scim_conflicts WHERE user_id = $1 AND kind <> 'create'`,
		} {
			if _, err := tx.ExecContext(ctx, q, userID); err != nil {
				return fmt.Errorf("scim unlink: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET sso_provider = NULL, sso_id = NULL, session_version = session_version + 1, updated_at = NOW(),
			        password_hash = CASE WHEN password_hash = '' THEN $2 ELSE password_hash END
			 WHERE id = $1`, userID, passwordHash); err != nil {
			return fmt.Errorf("scim unlink: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return nameID, left, nil
}
