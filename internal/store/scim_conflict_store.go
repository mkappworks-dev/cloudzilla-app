package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func scimConflictKey(c model.SCIMConflict) string {
	if c.Kind != model.SCIMConflictCreate && c.UserID != nil {
		return scimUserKey(*c.UserID)
	}
	return scimIdentityKey(c.SCIMProfile)
}

func scimUserKey(userID int64) string { return "user:" + strconv.FormatInt(userID, 10) }

func scimIdentityKey(p model.SCIMProfile) string {
	if p.ExternalID != "" {
		return "ext:" + p.ExternalID
	}
	return "name:" + p.UserName
}

func (s *SCIMStore) RecordConflict(ctx context.Context, c model.SCIMConflict) error {
	name, err := json.Marshal(c.Name)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO scim_conflicts (kind, identity_key, reason, user_id, idp_username, external_id, idp_email, idp_name, active, wanted_username)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		 ON CONFLICT (kind, identity_key) DO UPDATE
		   SET reason = EXCLUDED.reason, user_id = EXCLUDED.user_id, idp_username = EXCLUDED.idp_username, external_id = EXCLUDED.external_id,
		       idp_email = EXCLUDED.idp_email, idp_name = EXCLUDED.idp_name, active = EXCLUDED.active,
		       wanted_username = EXCLUDED.wanted_username, last_seen_at = NOW()`,
		c.Kind, scimConflictKey(c), c.Reason, c.UserID, c.UserName, c.ExternalID, c.Email, string(name), c.Active, c.WantedUsername); err != nil {
		return fmt.Errorf("scim conflict record: %w", err)
	}
	return nil
}

func (s *SCIMStore) ClearCreateConflict(ctx context.Context, p model.SCIMProfile) error {
	return clearCreateConflicts(ctx, s.db, p)
}

// clearCreateConflicts goes by address too: without an externalId, a person whose userName changed has a second row.
func clearCreateConflicts(ctx context.Context, db dbExec, p model.SCIMProfile) error {
	if _, err := db.ExecContext(ctx,
		`DELETE FROM scim_conflicts WHERE kind = $1 AND (identity_key = $2 OR external_id = '' AND lower(idp_email) = lower($3))`,
		model.SCIMConflictCreate, scimIdentityKey(p), p.Email); err != nil {
		return fmt.Errorf("scim conflict clear: %w", err)
	}
	return nil
}

// ClearEmailConflict drops a refused address that the identity provider has taken back. A conflict over email itself stays.
func (s *SCIMStore) ClearEmailConflict(ctx context.Context, userID int64, email string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM scim_conflicts WHERE kind = $1 AND identity_key = $2 AND idp_email <> $3`,
		model.SCIMConflictEmail, scimUserKey(userID), email); err != nil {
		return fmt.Errorf("scim conflict clear: %w", err)
	}
	return nil
}

func (s *SCIMStore) ClearUserConflict(ctx context.Context, kind string, userID int64) error {
	return clearSCIMConflict(ctx, s.db, kind, scimUserKey(userID))
}

func clearSCIMConflict(ctx context.Context, db dbExec, kind, key string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM scim_conflicts WHERE kind = $1 AND identity_key = $2`, kind, key); err != nil {
		return fmt.Errorf("scim conflict clear: %w", err)
	}
	return nil
}
