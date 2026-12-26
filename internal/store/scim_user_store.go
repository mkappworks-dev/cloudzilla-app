package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrSCIMUserExists    = errors.New("that userName or externalId is already provisioned")
	ErrSCIMIdentityTaken = errors.New("another account signs in with that NameID")
	ErrSCIMNoNameID      = errors.New("the field that holds the NameID is empty")
)

const scimUserColumns = `s.id, s.user_id, s.idp_username, s.external_id, s.idp_email, s.idp_name, s.active, s.given_username,
	s.created_at, s.updated_at, u.username, u.email, u.is_superadmin, u.password_hash <> ''`

const scimUserFrom = ` FROM scim_users s JOIN users u ON u.id = s.user_id `

func scanSCIMUser(row rowScanner) (*model.SCIMUser, error) {
	u := &model.SCIMUser{}
	var name []byte
	if err := row.Scan(&u.ID, &u.UserID, &u.UserName, &u.ExternalID, &u.Email, &name, &u.Active, &u.GivenUsername,
		&u.CreatedAt, &u.UpdatedAt, &u.Username, &u.AccountEmail, &u.IsSuperadmin, &u.HasPassword); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(name, &u.Name); err != nil {
		return nil, fmt.Errorf("scim user name: %w", err)
	}
	return u, nil
}

func scimWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "scim_users_idp_username_key", "scim_users_external_id_key", "scim_users_user_id_key":
			return ErrSCIMUserExists
		case "uq_users_sso":
			return ErrSCIMIdentityTaken
		case usersEmailKey, usersEmailLowerKey:
			return ErrEmailTaken
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

// The row stays locked until tx ends, so no account can be written with the old field while the setting changes.
func scimNameID(ctx context.Context, tx *sql.Tx, p model.SCIMProfile) (string, error) {
	var field string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(config->>$1, '') FROM sso_configs WHERE provider = $2 FOR SHARE`,
		model.SCIMKeyNameIDField, model.SSOProviderSCIM).Scan(&field)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("scim nameid field: %w", err)
	}
	id := p.NameID(model.SCIMNameIDField(map[string]string{model.SCIMKeyNameIDField: field}))
	if id == "" {
		return "", ErrSCIMNoNameID
	}
	return id, nil
}

func insertSCIMUser(ctx context.Context, tx *sql.Tx, userID int64, p model.SCIMProfile, givenUsername string) (string, error) {
	name, err := json.Marshal(p.Name)
	if err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO scim_users (user_id, idp_username, external_id, idp_email, idp_name, active, given_username)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		userID, p.UserName, p.ExternalID, p.Email, string(name), p.Active, givenUsername).Scan(&id); err != nil {
		return "", scimWriteError("scim user insert", err)
	}
	return id, nil
}

// CreateUser makes the account and its SCIM record, suspended when the identity provider sent it inactive.
func (s *SCIMStore) CreateUser(ctx context.Context, username string, p model.SCIMProfile) (*model.SCIMUser, error) {
	var id string
	err := s.inTx(ctx, "scim user create", func(tx *sql.Tx) error {
		nameID, err := scimNameID(ctx, tx, p)
		if err != nil {
			return err
		}
		u := &model.User{Username: username, Email: p.Email, Name: p.Name.String(), IsInvited: true}
		if err := insertUser(ctx, tx, u, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET sso_provider = 'saml', sso_id = $2,
			        suspended_at = CASE WHEN $3::boolean THEN NULL ELSE NOW() END, suspended_by_scim = NOT $3::boolean
			 WHERE id = $1`, u.ID, nameID, p.Active); err != nil {
			return scimWriteError("scim user create link", err)
		}
		id, err = insertSCIMUser(ctx, tx, u.ID, p, username)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

// AdoptUser starts managing the account that already signs in with p's NameID, leaving the account as it is. It returns
// nil when there is none. The record says active until Suspend has really closed the account.
func (s *SCIMStore) AdoptUser(ctx context.Context, p model.SCIMProfile) (*model.SCIMUser, error) {
	var id string
	err := s.inTx(ctx, "scim user adopt", func(tx *sql.Tx) error {
		nameID, err := scimNameID(ctx, tx, p)
		if err != nil {
			return err
		}
		var userID int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE sso_provider = 'saml' AND sso_id = $1 FOR UPDATE`, nameID).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("scim user adopt: %w", err)
		}
		p.Active = true
		id, err = insertSCIMUser(ctx, tx, userID, p, "")
		return err
	})
	if err != nil || id == "" {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

func (s *SCIMStore) GetUser(ctx context.Context, id string) (*model.SCIMUser, error) {
	u, err := scanSCIMUser(s.db.QueryRowContext(ctx, `SELECT `+scimUserColumns+scimUserFrom+`WHERE s.id::text = lower($1)`, id))
	if err != nil {
		return nil, fmt.Errorf("scim user get: %w", err)
	}
	return u, nil
}

func (s *SCIMStore) GetUserByAccount(ctx context.Context, userID int64) (*model.SCIMUser, error) {
	u, err := scanSCIMUser(s.db.QueryRowContext(ctx, `SELECT `+scimUserColumns+scimUserFrom+`WHERE s.user_id = $1`, userID))
	if err != nil {
		return nil, fmt.Errorf("scim user get by account: %w", err)
	}
	return u, nil
}

func (s *SCIMStore) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scim_users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("scim user count: %w", err)
	}
	return n, nil
}

func (s *SCIMStore) IdentityProvisioned(ctx context.Context, userName, externalID string) (bool, error) {
	var found bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM scim_users WHERE lower(idp_username) = lower($1) OR (external_id <> '' AND external_id = $2))`,
		userName, externalID).Scan(&found); err != nil {
		return false, fmt.Errorf("scim identity lookup: %w", err)
	}
	return found, nil
}

var scimUserFilters = map[string]string{
	model.SCIMFieldID:          `s.id::text = lower(%s)`,
	model.SCIMFieldUserName:    `lower(s.idp_username) = lower(%s)`,
	model.SCIMFieldExternalID:  `s.external_id = %s`,
	model.SCIMFieldDisplayName: `lower(s.idp_name->>'display') = lower(%s)`,
}

func scimWhere(filters map[string]string, terms []model.SCIMTerm) (string, []any) {
	conds, args := []string{"TRUE"}, make([]any, 0, len(terms))
	for _, t := range terms {
		cond, ok := filters[t.Field]
		if !ok {
			cond = `%s::text IS NULL`
		}
		args = append(args, t.Value)
		conds = append(conds, fmt.Sprintf(cond, fmt.Sprintf("$%d", len(args))))
	}
	return ` WHERE ` + strings.Join(conds, " AND "), args
}

func (s *SCIMStore) ListUsers(ctx context.Context, q model.SCIMQuery) ([]model.SCIMUser, int, error) {
	where, args := scimWhere(scimUserFilters, q.Terms)
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+scimUserFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("scim user list count: %w", err)
	}
	if q.Limit == 0 || total == 0 {
		return nil, total, nil
	}
	n := len(args)
	rows, err := s.db.QueryContext(ctx, `SELECT `+scimUserColumns+scimUserFrom+where+
		fmt.Sprintf(` ORDER BY s.created_at, s.id LIMIT $%d OFFSET $%d`, n+1, n+2), append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("scim user list: %w", err)
	}
	defer rows.Close()
	var out []model.SCIMUser
	for rows.Next() {
		u, err := scanSCIMUser(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scim user list: %w", err)
		}
		out = append(out, *u)
	}
	return out, total, rows.Err()
}

// EmailOwner finds the account that holds the address, additional ones included; 0 is nobody. An unproven additional
// address older than a day counts for nothing, as in migration 125.
func (s *SCIMStore) EmailOwner(ctx context.Context, email string) (int64, error) {
	return s.ownerID(ctx, "scim email owner",
		`SELECT id FROM users WHERE lower(email) = lower($1)
		 UNION ALL
		 SELECT user_id FROM user_emails WHERE lower(email) = lower($1)
		    AND (verified_at IS NOT NULL OR created_at >= NOW() - INTERVAL '24 hours')
		 LIMIT 1`, email)
}

// UsernameOwner finds the account that has the name now; 0 also covers an organization, a held name and a deleted account.
func (s *SCIMStore) UsernameOwner(ctx context.Context, name string) (int64, error) {
	return s.ownerID(ctx, "scim username owner", `SELECT id FROM users WHERE lower(username) = lower($1) AND `+notBuiltIn+` LIMIT 1`, name)
}

func (s *SCIMStore) ownerID(ctx context.Context, op, query, value string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, query, value).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return id, nil
}
