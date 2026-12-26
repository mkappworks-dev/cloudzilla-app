package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrSCIMConflictChanged    = errors.New("the conflict changed since it was shown")
	ErrSCIMNoAccount          = errors.New("no account is in the way, so there is nothing to link")
	ErrSCIMLDAPAccount        = errors.New("the account signs in through LDAP")
	ErrSCIMAlreadyProvisioned = errors.New("the account is already provisioned as someone else")
	ErrSCIMSuperadminAlone    = errors.New("a superadmin's account is linked on its own")
)

// EmailVerified is about the address the identity provider sent. That the account proved some other address says nothing
// about whose it is: anyone can register a colleague's username first.
const scimConflictColumns = `c.id, c.kind, c.reason, c.user_id, c.idp_username, c.external_id, c.idp_email, c.idp_name, c.active,
	c.wanted_username, c.created_at, c.last_seen_at,
	COALESCE(u.username, ''), COALESCE(u.email, ''), COALESCE(u.is_superadmin, FALSE), COALESCE(u.sso_provider, ''), COALESCE(u.sso_id, ''), u.created_at,
	COALESCE(lower(u.email) = lower(c.idp_email), FALSE) OR ue.id IS NOT NULL,
	COALESCE(lower(u.email) = lower(c.idp_email) AND u.email_verified_at IS NOT NULL, FALSE) OR ue.verified_at IS NOT NULL`

const scimConflictFrom = ` FROM scim_conflicts c LEFT JOIN users u ON u.id = c.user_id
	LEFT JOIN user_emails ue ON ue.user_id = c.user_id AND lower(ue.email) = lower(c.idp_email) `

func scanSCIMConflict(row rowScanner) (*model.SCIMConflict, error) {
	c := &model.SCIMConflict{}
	var name []byte
	if err := row.Scan(&c.ID, &c.Kind, &c.Reason, &c.UserID, &c.UserName, &c.ExternalID, &c.Email, &name, &c.Active,
		&c.WantedUsername, &c.CreatedAt, &c.LastSeenAt, &c.Username, &c.AccountEmail, &c.IsSuperadmin, &c.SSOProvider, &c.SSOID,
		&c.AccountCreatedAt, &c.HasEmail, &c.EmailVerified); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(name, &c.Name); err != nil {
		return nil, fmt.Errorf("scim conflict name: %w", err)
	}
	return c, nil
}

// ListConflicts leaves out those that an edit of the account has settled since: the identity provider may not send the
// value again for weeks.
func (s *SCIMStore) ListConflicts(ctx context.Context) ([]model.SCIMConflict, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+scimConflictColumns+`,
		(SELECT MAX(a.created_at) FROM audit_log a WHERE a.actor_id = c.user_id AND a.action = $1)`+scimConflictFrom+`
		WHERE NOT (c.kind = 'email' AND lower(u.email) = lower(c.idp_email))
		  AND NOT (c.kind = 'rename' AND u.username = c.wanted_username)
		ORDER BY c.created_at, c.id`, model.AuditActionLogin)
	if err != nil {
		return nil, fmt.Errorf("scim conflict list: %w", err)
	}
	defer rows.Close()
	var out []model.SCIMConflict
	for rows.Next() {
		var lastSignIn sql.NullTime
		c, err := scanSCIMConflict(scanWith{rows, &lastSignIn})
		if err != nil {
			return nil, fmt.Errorf("scim conflict list: %w", err)
		}
		if lastSignIn.Valid {
			c.LastSignIn = &lastSignIn.Time
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

type scanWith struct {
	row   rowScanner
	extra any
}

func (s scanWith) Scan(dest ...any) error { return s.row.Scan(append(dest, s.extra)...) }

func (s *SCIMStore) GetConflict(ctx context.Context, id int64) (*model.SCIMConflict, error) {
	c, err := scanSCIMConflict(s.db.QueryRowContext(ctx, `SELECT `+scimConflictColumns+scimConflictFrom+`WHERE c.id = $1`, id))
	if err != nil {
		return nil, fmt.Errorf("scim conflict get: %w", err)
	}
	return c, nil
}

// lockSCIMConflict refuses a row that no longer says what the admin saw.
func lockSCIMConflict(ctx context.Context, tx *sql.Tx, id int64, kind, seen string) (*model.SCIMConflict, error) {
	c, err := scanSCIMConflict(tx.QueryRowContext(ctx, `SELECT `+scimConflictColumns+scimConflictFrom+`WHERE c.id = $1 FOR UPDATE OF c`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSCIMConflictChanged
	}
	if err != nil {
		return nil, fmt.Errorf("scim conflict lock: %w", err)
	}
	if c.Kind != kind || c.Seen() != seen {
		return nil, ErrSCIMConflictChanged
	}
	return c, nil
}

func deleteSCIMConflict(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM scim_conflicts WHERE id = $1`, id); err != nil {
		return fmt.Errorf("scim conflict delete: %w", err)
	}
	return nil
}

func (s *SCIMStore) DeleteConflict(ctx context.Context, id int64) error {
	return s.inTx(ctx, "scim conflict delete", func(tx *sql.Tx) error { return deleteSCIMConflict(ctx, tx, id) })
}

type SCIMLink struct {
	ConflictID int64
	Seen       string
	// Revoke deletes tokens, keys and passkeys, which a stranger who registered the address first may still hold.
	Revoke bool
}

type SCIMLinked struct {
	Conflict model.SCIMConflict
	Revoked  *model.RevokedCredentials
}

// Link hands accounts to the identity provider, all of them or none. An ordinary account loses its password and Google
// sign-in and takes the address sent; a superadmin keeps all three, as the way in when the identity provider is down.
func (s *SCIMStore) Link(ctx context.Context, links []SCIMLink) ([]SCIMLinked, error) {
	links = slices.Clone(links)
	slices.SortFunc(links, func(a, b SCIMLink) int { return int(a.ConflictID - b.ConflictID) })
	out := make([]SCIMLinked, 0, len(links))
	err := s.inTx(ctx, "scim link", func(tx *sql.Tx) error {
		for _, l := range links {
			linked, err := linkSCIMConflict(ctx, tx, l, len(links) == 1)
			if err != nil {
				return err
			}
			out = append(out, *linked)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func linkSCIMConflict(ctx context.Context, tx *sql.Tx, l SCIMLink, alone bool) (*SCIMLinked, error) {
	c, err := lockSCIMConflict(ctx, tx, l.ConflictID, model.SCIMConflictCreate, l.Seen)
	if err != nil {
		return nil, err
	}
	if c.UserID == nil {
		return nil, ErrSCIMNoAccount
	}
	nameID, err := scimNameID(ctx, tx, c.SCIMProfile)
	if err != nil {
		return nil, err
	}
	userID := *c.UserID
	if !c.Active {
		if err := keepActiveSuperadmin(ctx, tx, userID); err != nil {
			return nil, err
		}
	}
	var superadmin, provisioned bool
	var provider, ssoID string
	if err := tx.QueryRowContext(ctx,
		`SELECT is_superadmin, COALESCE(sso_provider, ''), COALESCE(sso_id, ''), EXISTS (SELECT 1 FROM scim_users s WHERE s.user_id = users.id)
		 FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&superadmin, &provider, &ssoID, &provisioned); err != nil {
		return nil, fmt.Errorf("scim link lock: %w", err)
	}
	switch {
	// Only the conflict was locked when Seen was checked.
	case superadmin != c.IsSuperadmin, provider != c.SSOProvider, ssoID != c.SSOID:
		return nil, ErrSCIMConflictChanged
	case provider == "ldap":
		return nil, ErrSCIMLDAPAccount
	case provisioned:
		return nil, ErrSCIMAlreadyProvisioned
	case superadmin && !alone:
		return nil, ErrSCIMSuperadminAlone
	}
	out := &SCIMLinked{Conflict: *c}
	if l.Revoke {
		revoked, err := revokeCredentials(ctx, tx, userID)
		if err != nil {
			return nil, err
		}
		out.Revoked = &revoked
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET sso_provider = $2, sso_id = $3, session_version = session_version + 1, updated_at = NOW(),
		        password_hash  = CASE WHEN is_superadmin THEN password_hash  ELSE '' END,
		        oauth_provider = CASE WHEN is_superadmin THEN oauth_provider ELSE '' END,
		        oauth_id       = CASE WHEN is_superadmin THEN oauth_id       ELSE '' END
		 WHERE id = $1`, userID, model.SSOProviderSAML, nameID); err != nil {
		return nil, scimWriteError("scim link", err)
	}
	// A stranger's address would otherwise go on receiving the account's reset links.
	if !superadmin && c.AccountEmail != c.Email {
		if err := moveSCIMEmail(ctx, tx, userID, c.Email); err != nil {
			return nil, err
		}
	}
	if _, err := insertSCIMUser(ctx, tx, userID, c.SCIMProfile, ""); err != nil {
		return nil, err
	}
	if c.Active {
		_, err = liftSCIMSuspension(ctx, tx, userID)
	} else {
		_, err = tx.ExecContext(ctx,
			`UPDATE users SET suspended_at = NOW(), suspended_by_scim = TRUE WHERE id = $1 AND suspended_at IS NULL`, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("scim link active: %w", err)
	}
	return out, clearCreateConflicts(ctx, tx, c.SCIMProfile)
}

// ApproveIdentity gives a superadmin the identity SetIdentity refused, and returns the account with the old one.
func (s *SCIMStore) ApproveIdentity(ctx context.Context, conflictID int64, seen string) (*model.SCIMUser, *model.SCIMConflict, error) {
	var u *model.SCIMUser
	var c *model.SCIMConflict
	err := s.inTx(ctx, "scim approve", func(tx *sql.Tx) error {
		var err error
		if c, err = lockSCIMConflict(ctx, tx, conflictID, model.SCIMConflictIdentity, seen); err != nil {
			return err
		}
		if c.UserID == nil {
			return ErrSCIMConflictChanged
		}
		if u, err = setSCIMIdentity(ctx, tx, *c.UserID, c.SCIMProfile, true); err != nil {
			return err
		}
		return deleteSCIMConflict(ctx, tx, c.ID)
	})
	return u, c, err
}
