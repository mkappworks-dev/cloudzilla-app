package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type CISecretStore struct{ db txConn }

func NewCISecretStore(db *sql.DB) *CISecretStore { return &CISecretStore{db: txConn{db}} }

// SecretOwner is what a secret belongs to. Its column goes into SQL, so only the constructors below make one.
type SecretOwner struct {
	column string
	id     int64
}

func RepoSecrets(id int64) SecretOwner        { return SecretOwner{"repo_id", id} }
func OrgSecrets(id int64) SecretOwner         { return SecretOwner{"org_id", id} }
func EnvironmentSecrets(id int64) SecretOwner { return SecretOwner{"environment_id", id} }

type SecretRow struct {
	ID            int64
	Name          string
	ValueEnc      []byte
	CreatedBy     *int64
	CreatedByName string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (s *CISecretStore) Upsert(ctx context.Context, o SecretOwner, name string, sealed []byte, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO ci_secrets (`+o.column+`, name, value_enc, created_by) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (`+o.column+`, name) WHERE `+o.column+` IS NOT NULL
		 DO UPDATE SET value_enc = EXCLUDED.value_enc, updated_at = NOW()`,
		o.id, name, sealed, userID)
	if err != nil {
		return fmt.Errorf("upsert ci secret: %w", err)
	}
	return nil
}

func (s *CISecretStore) Delete(ctx context.Context, o SecretOwner, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM ci_secrets WHERE `+o.column+` = $1 AND name = $2`, o.id, name)
	if err != nil {
		return false, fmt.Errorf("delete ci secret: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *CISecretStore) Count(ctx context.Context, o SecretOwner) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ci_secrets WHERE `+o.column+` = $1`, o.id).Scan(&n)
	return n, err
}

func (s *CISecretStore) Exists(ctx context.Context, o SecretOwner, name string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM ci_secrets WHERE `+o.column+` = $1 AND name = $2)`, o.id, name).Scan(&ok)
	return ok, err
}

func (s *CISecretStore) List(ctx context.Context, o SecretOwner, withValues bool) ([]SecretRow, error) {
	return s.list(ctx, `s.`+o.column+` = $1`, o.id, withValues)
}

// Precedence between the owners is applied by the service, never in SQL.
func (s *CISecretStore) ListOrgOfRepo(ctx context.Context, repoID int64, withValues bool) ([]SecretRow, error) {
	return s.list(ctx, `s.org_id = (SELECT org_id FROM repositories WHERE id = $1)`, repoID, withValues)
}

// where must be a constant clause over $1, never caller text.
func (s *CISecretStore) list(ctx context.Context, where string, id int64, withValues bool) ([]SecretRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.id, s.name, CASE WHEN $2 THEN s.value_enc ELSE ''::bytea END, s.created_by, COALESCE(u.username, ''), s.created_at, s.updated_at
		   FROM ci_secrets s LEFT JOIN users u ON u.id = s.created_by
		  WHERE `+where+` ORDER BY s.name`, id, withValues)
	if err != nil {
		return nil, fmt.Errorf("list ci secrets: %w", err)
	}
	defer rows.Close()
	var out []SecretRow
	for rows.Next() {
		var r SecretRow
		if err := rows.Scan(&r.ID, &r.Name, &r.ValueEnc, &r.CreatedBy, &r.CreatedByName, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
