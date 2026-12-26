package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrTooManySCIMTokens = errors.New("there are already two SCIM tokens")

type SCIMStore struct{ db *sql.DB }

func NewSCIMStore(db *sql.DB) *SCIMStore { return &SCIMStore{db: db} }

func (s *SCIMStore) inTx(ctx context.Context, op string, fn func(*sql.Tx) error) error {
	return inTx(ctx, s.db, op, fn)
}

func inTx(ctx context.Context, db *sql.DB, op string, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: begin: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", op, err)
	}
	return nil
}

func (s *SCIMStore) CreateToken(ctx context.Context, name, tokenHash string, createdBy int64, expiresAt *time.Time) (*model.SCIMToken, error) {
	t := &model.SCIMToken{Name: name, ExpiresAt: expiresAt}
	err := s.inTx(ctx, "scim token create", func(tx *sql.Tx) error {
		// Counting takes the lock too, so two admins can't each add a second token.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('scim'), hashtext('tokens'))`); err != nil {
			return fmt.Errorf("scim token create lock: %w", err)
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scim_tokens`).Scan(&n); err != nil {
			return fmt.Errorf("scim token count: %w", err)
		}
		if n >= model.SCIMMaxTokens {
			return ErrTooManySCIMTokens
		}
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO scim_tokens (name, token_hash, created_by_id, expires_at) VALUES ($1, $2, $3, $4) RETURNING id, created_at`,
			name, tokenHash, createdBy, expiresAt).Scan(&t.ID, &t.CreatedAt); err != nil {
			return fmt.Errorf("scim token create: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (s *SCIMStore) ListTokens(ctx context.Context) ([]model.SCIMToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.name, t.created_by_id, COALESCE(u.username, ''), t.created_at, t.expires_at, t.last_used_at
		 FROM scim_tokens t LEFT JOIN users u ON u.id = t.created_by_id ORDER BY t.id`)
	if err != nil {
		return nil, fmt.Errorf("scim token list: %w", err)
	}
	defer rows.Close()
	var out []model.SCIMToken
	for rows.Next() {
		var t model.SCIMToken
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedByID, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt); err != nil {
			return nil, fmt.Errorf("scim token list: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken returns the deleted token's name.
func (s *SCIMStore) DeleteToken(ctx context.Context, id int64) (string, error) {
	var name string
	if err := s.db.QueryRowContext(ctx, `DELETE FROM scim_tokens WHERE id = $1 RETURNING name`, id).Scan(&name); err != nil {
		return "", fmt.Errorf("scim token delete: %w", err)
	}
	return name, nil
}

func (s *SCIMStore) GetToken(ctx context.Context, tokenHash string) (*model.SCIMToken, error) {
	t := &model.SCIMToken{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, created_by_id, created_at, expires_at, last_used_at FROM scim_tokens WHERE token_hash = $1`, tokenHash,
	).Scan(&t.ID, &t.Name, &t.CreatedByID, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt)
	if err != nil {
		return nil, fmt.Errorf("scim token get: %w", err)
	}
	return t, nil
}

func (s *SCIMStore) TouchToken(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE scim_tokens SET last_used_at = NOW() WHERE id = $1`, id); err != nil {
		return fmt.Errorf("scim token touch: %w", err)
	}
	return nil
}
