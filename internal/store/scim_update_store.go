package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrSCIMSuperadmin = errors.New("a superadmin's identity needs approval")

// lockSCIMUser locks the account before its SCIM record, the order every writer here uses.
func lockSCIMUser(ctx context.Context, tx *sql.Tx, userID int64) (*model.SCIMUser, error) {
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		return nil, fmt.Errorf("scim user lock: %w", err)
	}
	u, err := scanSCIMUser(tx.QueryRowContext(ctx, `SELECT `+scimUserColumns+scimUserFrom+`WHERE s.user_id = $1 FOR UPDATE OF s`, userID))
	if err != nil {
		return nil, fmt.Errorf("scim user lock: %w", err)
	}
	return u, nil
}

// SetIdentity moves the SAML link with userName and externalId, and returns what they were. A superadmin's needs
// ApproveIdentity, unless only the case of userName differs.
func (s *SCIMStore) SetIdentity(ctx context.Context, userID int64, p model.SCIMProfile) (model.SCIMProfile, error) {
	var old model.SCIMProfile
	err := s.inTx(ctx, "scim user identity", func(tx *sql.Tx) error {
		u, err := setSCIMIdentity(ctx, tx, userID, p, false)
		if err == nil {
			old = u.SCIMProfile
		}
		return err
	})
	return old, err
}

// setSCIMIdentity returns the account as it was.
func setSCIMIdentity(ctx context.Context, tx *sql.Tx, userID int64, p model.SCIMProfile, approved bool) (*model.SCIMUser, error) {
	nameID, err := scimNameID(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	u, err := lockSCIMUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	same := asciiLower(u.UserName) == asciiLower(p.UserName) && u.ExternalID == p.ExternalID
	if u.IsSuperadmin && !approved && !same {
		return nil, ErrSCIMSuperadmin
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE scim_users SET idp_username = $2, external_id = $3, updated_at = NOW() WHERE user_id = $1`,
		userID, p.UserName, p.ExternalID); err != nil {
		return nil, scimWriteError("scim user identity", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET sso_provider = $2, sso_id = $3, updated_at = NOW() WHERE id = $1 AND sso_id IS DISTINCT FROM $3`,
		userID, model.SSOProviderSAML, nameID); err != nil {
		return nil, scimWriteError("scim user identity link", err)
	}
	return u, nil
}

// asciiLower folds no more than SAML sign-in does (GetProvisionedUserByNameID).
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// SetName reports whether the account's own name was written too, which it never is for a superadmin.
func (s *SCIMStore) SetName(ctx context.Context, userID int64, n model.SCIMName, apply bool) (bool, error) {
	var applied bool
	err := s.inTx(ctx, "scim user name", func(tx *sql.Tx) error {
		u, err := lockSCIMUser(ctx, tx, userID)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE scim_users SET idp_name = $2, updated_at = NOW() WHERE user_id = $1`, userID, string(raw)); err != nil {
			return fmt.Errorf("scim user name: %w", err)
		}
		if applied = apply && !u.IsSuperadmin; !applied {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET name = $2, updated_at = NOW() WHERE id = $1`, userID, n.String()); err != nil {
			return fmt.Errorf("scim user name: %w", err)
		}
		return nil
	})
	return applied, err
}

func (s *SCIMStore) SetGivenUsername(ctx context.Context, userID int64, name string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE scim_users SET given_username = $2, updated_at = NOW() WHERE user_id = $1`, userID, name); err != nil {
		return fmt.Errorf("scim user given username: %w", err)
	}
	return nil
}

type SCIMEmailOutcome int

const (
	SCIMEmailApplied SCIMEmailOutcome = iota
	SCIMEmailKeptForPassword
	SCIMEmailKeptForSuperadmin
)

// SetEmail records what the identity provider sent and moves the account's address to it. An account with a password
// keeps its own, since a reset link goes there. A taken address is ErrEmailTaken and changes nothing.
func (s *SCIMStore) SetEmail(ctx context.Context, userID int64, email string) (SCIMEmailOutcome, error) {
	outcome := SCIMEmailApplied
	err := s.inTx(ctx, "scim user email", func(tx *sql.Tx) error {
		u, err := lockSCIMUser(ctx, tx, userID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE scim_users SET idp_email = $2, updated_at = NOW() WHERE user_id = $1`, userID, email); err != nil {
			return fmt.Errorf("scim user email: %w", err)
		}
		switch {
		case u.AccountEmail == email:
			return nil
		case u.IsSuperadmin:
			outcome = SCIMEmailKeptForSuperadmin
			return nil
		case u.HasPassword:
			outcome = SCIMEmailKeptForPassword
			return nil
		}
		return moveSCIMEmail(ctx, tx, userID, email)
	})
	return outcome, err
}

func moveSCIMEmail(ctx context.Context, tx *sql.Tx, userID int64, email string) error {
	// The person's own additional address becomes the primary one, with its proof; migration 125 refuses it in both places.
	var verified sql.NullTime
	err := tx.QueryRowContext(ctx, `DELETE FROM user_emails WHERE user_id = $1 AND lower(email) = lower($2) RETURNING verified_at`,
		userID, email).Scan(&verified)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("scim user email: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET email = $2, updated_at = NOW(),
		        email_verified_at = CASE WHEN lower(email) = lower($2) THEN email_verified_at ELSE $3 END
		 WHERE id = $1`, userID, email, verified); err != nil {
		return scimWriteError("scim user email", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE email_verification_tokens SET used_at = NOW() WHERE user_id = $1 AND used_at IS NULL`, userID); err != nil {
		return fmt.Errorf("scim user email: %w", err)
	}
	return nil
}
