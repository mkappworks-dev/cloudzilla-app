package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// AccessTokenStore provides database operations for personal access tokens.
type AccessTokenStore struct{ db *sql.DB }

// NewAccessTokenStore creates an AccessTokenStore backed by the given database.
func NewAccessTokenStore(db *sql.DB) *AccessTokenStore { return &AccessTokenStore{db: db} }

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *AccessTokenStore) Create(ctx context.Context, t *model.AccessToken) error {
	return s.insert(ctx, s.db, t)
}

// CreateTx inserts t inside tx, for callers that must commit it with other changes.
func (s *AccessTokenStore) CreateTx(ctx context.Context, tx *sql.Tx, t *model.AccessToken) error {
	return s.insert(ctx, tx, t)
}

func (s *AccessTokenStore) insert(ctx context.Context, q queryRower, t *model.AccessToken) error {
	t.ScopesRaw = strings.Join(t.Scopes, ",")
	t.TargetsRaw = strings.Join(t.Targets, ",")
	ids := make([]string, len(t.TargetIDs))
	for i, id := range t.TargetIDs {
		ids[i] = strconv.FormatInt(id, 10)
	}
	err := q.QueryRowContext(ctx,
		`INSERT INTO access_tokens (user_id, name, token_hash, last_eight, scopes, expires_at, signing_key, targets, target_ids)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id, created_at`,
		t.UserID, t.Name, t.TokenHash, t.LastEight, t.ScopesRaw, t.ExpiresAt, t.SigningKey, t.TargetsRaw, strings.Join(ids, ","),
	).Scan(&t.ID, &t.CreatedAt)
	if err != nil {
		return fmt.Errorf("access token create: %w", err)
	}
	return nil
}

func (s *AccessTokenStore) ListByUser(ctx context.Context, userID int64) ([]model.AccessToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, name, token_hash, last_eight, scopes, last_used_at, expires_at, created_at, signing_key, targets
		 FROM access_tokens WHERE user_id = $1 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("access token list by user: %w", err)
	}
	defer rows.Close()
	var tokens []model.AccessToken
	for rows.Next() {
		var t model.AccessToken
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.TokenHash, &t.LastEight, &t.ScopesRaw,
			&t.LastUsedAt, &t.ExpiresAt, &t.CreatedAt, &t.SigningKey, &t.TargetsRaw); err != nil {
			return nil, err
		}
		if t.ScopesRaw != "" {
			t.Scopes = strings.Split(t.ScopesRaw, ",")
		}
		if t.TargetsRaw != "" {
			t.Targets = strings.Split(t.TargetsRaw, ",")
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

func (s *AccessTokenStore) GetByHash(ctx context.Context, tokenHash string) (*model.AccessToken, error) {
	t := &model.AccessToken{}
	var targetIDs string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, user_id, name, token_hash, last_eight, scopes, last_used_at, expires_at, created_at, signing_key, targets, target_ids
		 FROM access_tokens WHERE token_hash = $1`,
		tokenHash,
	).Scan(&t.ID, &t.UserID, &t.Name, &t.TokenHash, &t.LastEight, &t.ScopesRaw,
		&t.LastUsedAt, &t.ExpiresAt, &t.CreatedAt, &t.SigningKey, &t.TargetsRaw, &targetIDs)
	if err != nil {
		return nil, fmt.Errorf("access token get by hash: %w", err)
	}
	if t.ScopesRaw != "" {
		t.Scopes = strings.Split(t.ScopesRaw, ",")
	}
	if t.TargetsRaw != "" {
		t.Targets = strings.Split(t.TargetsRaw, ",")
	}
	if targetIDs != "" {
		for _, raw := range strings.Split(targetIDs, ",") {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("access token target id: %w", err)
			}
			t.TargetIDs = append(t.TargetIDs, id)
		}
	}
	return t, nil
}

// ClaimNonce records nonce for tokenID until ttl from now, reporting false
// when it was already used, so a signed request can't be replayed.
func (s *AccessTokenStore) ClaimNonce(ctx context.Context, tokenID int64, nonce string, ttl time.Duration) (bool, error) {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM access_token_nonces WHERE token_id = $1 AND expires_at < NOW()`, tokenID); err != nil {
		return false, fmt.Errorf("access token prune nonces: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO access_token_nonces (token_id, nonce, expires_at)
		 VALUES ($1, $2, NOW() + make_interval(secs => $3)) ON CONFLICT DO NOTHING`,
		tokenID, nonce, ttl.Seconds())
	if err != nil {
		return false, fmt.Errorf("access token claim nonce: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("access token claim nonce rows: %w", err)
	}
	return n == 1, nil
}

func (s *AccessTokenStore) UpdateLastUsed(ctx context.Context, tokenID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE access_tokens SET last_used_at = NOW() WHERE id = $1`,
		tokenID,
	)
	return err
}

func (s *AccessTokenStore) Delete(ctx context.Context, tokenID, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM access_tokens WHERE id = $1 AND user_id = $2`,
		tokenID, userID,
	)
	return err
}

// TargetID returns the id of what a token target, "owner/repo" or "org", names
// now, or 0 for nothing.
func (s *AccessTokenStore) TargetID(ctx context.Context, target string) (int64, error) {
	query, args := `SELECT id FROM organizations WHERE lower(name) = lower($1) ORDER BY name = $1 DESC LIMIT 1`, []any{target}
	if owner, name, ok := strings.Cut(target, "/"); ok {
		// A trashed repo holds its path until a live one takes it, so a token can still restore it.
		query, args = `SELECT id FROM repositories WHERE lower(owner_name) = lower($1) AND lower(name) = lower($2)
			ORDER BY deleted_at DESC NULLS FIRST LIMIT 1`, []any{owner, name}
	}
	var id int64
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("access token target id: %w", err)
	}
	return id, nil
}
