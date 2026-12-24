package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrCacheExists = errors.New("cache key already saved")

type CICacheStore struct{ db *sql.DB }

func NewCICacheStore(db *sql.DB) *CICacheStore { return &CICacheStore{db: db} }

const ciCacheColumns = `id, repo_id, scope, key, version, size, sha256, storage_key, created_at, last_used_at`

func scanCICache(sc interface{ Scan(...any) error }) (*model.CICache, error) {
	var c model.CICache
	if err := sc.Scan(&c.ID, &c.RepoID, &c.Scope, &c.Key, &c.Version, &c.Size, &c.SHA256, &c.StorageKey, &c.CreatedAt, &c.LastUsedAt); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *CICacheStore) one(ctx context.Context, query string, args ...any) (*model.CICache, error) {
	c, err := scanCICache(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ci cache lookup: %w", err)
	}
	return c, nil
}

// Exact returns nil when the scope has no such cache.
func (s *CICacheStore) Exact(ctx context.Context, repoID int64, scope, version, key string) (*model.CICache, error) {
	return s.one(ctx, `SELECT `+ciCacheColumns+` FROM ci_caches WHERE repo_id = $1 AND scope = $2 AND version = $3 AND key = $4`,
		repoID, scope, version, key)
}

// NewestWithPrefix returns nil when the scope has no such cache.
func (s *CICacheStore) NewestWithPrefix(ctx context.Context, repoID int64, scope, version, prefix string) (*model.CICache, error) {
	return s.one(ctx, `SELECT `+ciCacheColumns+` FROM ci_caches
		 WHERE repo_id = $1 AND scope = $2 AND version = $3 AND starts_with(key, $4)
		 ORDER BY created_at DESC, id DESC LIMIT 1`, repoID, scope, version, prefix)
}

func (s *CICacheStore) Touch(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE ci_caches SET last_used_at = NOW() WHERE id = $1`, id)
	return err
}

// Insert returns the object keys of the caches it evicted to stay within repoCap. The caller makes sure c alone fits.
func (s *CICacheStore) Insert(ctx context.Context, c *model.CICache, repoCap int64) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("ci cache begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Without the lock two parallel saves each see room for themselves and pass the cap together.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('ci_caches'), ($1 % 2147483647)::int)`, c.RepoID); err != nil {
		return nil, fmt.Errorf("ci cache lock: %w", err)
	}
	var exists bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM ci_caches WHERE repo_id = $1 AND scope = $2 AND version = $3 AND key = $4)`,
		c.RepoID, c.Scope, c.Version, c.Key).Scan(&exists); err != nil {
		return nil, fmt.Errorf("ci cache exists: %w", err)
	}
	if exists {
		return nil, ErrCacheExists
	}
	// kept is the running size from the most recently used down, so every row past the room left is the least used.
	evicted, err := collectKeys(tx.QueryContext(ctx,
		`DELETE FROM ci_caches WHERE id IN (
		   SELECT id FROM (SELECT id, SUM(size) OVER (ORDER BY last_used_at DESC, id DESC) AS kept
		                   FROM ci_caches WHERE repo_id = $1) t
		   WHERE kept > $2) RETURNING storage_key`, c.RepoID, repoCap-c.Size))
	if err != nil {
		return nil, fmt.Errorf("ci cache evict: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO ci_caches (repo_id, scope, key, version, size, sha256, storage_key)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at, last_used_at`,
		c.RepoID, c.Scope, c.Key, c.Version, c.Size, c.SHA256, c.StorageKey).Scan(&c.ID, &c.CreatedAt, &c.LastUsedAt); err != nil {
		return nil, fmt.Errorf("ci cache insert: %w", err)
	}
	return evicted, tx.Commit()
}

func (s *CICacheStore) Use(ctx context.Context, repoID int64) (model.CICacheUse, error) {
	var u model.CICacheUse
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size), 0) FROM ci_caches WHERE repo_id = $1`, repoID).
		Scan(&u.Count, &u.Bytes)
	return u, err
}

func (s *CICacheStore) ListRecent(ctx context.Context, repoID int64, limit int) ([]model.CICache, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+ciCacheColumns+` FROM ci_caches WHERE repo_id = $1 ORDER BY last_used_at DESC, id DESC LIMIT $2`, repoID, limit)
	if err != nil {
		return nil, fmt.Errorf("ci cache list: %w", err)
	}
	defer rows.Close()
	var out []model.CICache
	for rows.Next() {
		c, err := scanCICache(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// A delete method returns the object keys of the rows it removed: the caller deletes the objects after this commits.

func (s *CICacheStore) Delete(ctx context.Context, repoID, id int64) ([]string, error) {
	return s.deleteKeys(ctx, `DELETE FROM ci_caches WHERE repo_id = $1 AND id = $2 RETURNING storage_key`, repoID, id)
}

func (s *CICacheStore) DeleteForRepo(ctx context.Context, repoID int64) ([]string, error) {
	return s.deleteKeys(ctx, `DELETE FROM ci_caches WHERE repo_id = $1 RETURNING storage_key`, repoID)
}

func (s *CICacheStore) DeleteUnused(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	return s.deleteKeys(ctx,
		`DELETE FROM ci_caches WHERE id IN (SELECT id FROM ci_caches WHERE last_used_at < $1 LIMIT $2) RETURNING storage_key`,
		cutoff, limit)
}

func (s *CICacheStore) DeleteOrphans(ctx context.Context, limit int) ([]string, error) {
	return s.deleteKeys(ctx,
		`DELETE FROM ci_caches WHERE id IN (SELECT c.id FROM ci_caches c
		   WHERE NOT EXISTS (SELECT 1 FROM repositories r WHERE r.id = c.repo_id) LIMIT $1) RETURNING storage_key`, limit)
}

func (s *CICacheStore) deleteKeys(ctx context.Context, query string, args ...any) ([]string, error) {
	keys, err := collectKeys(s.db.QueryContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("ci cache delete: %w", err)
	}
	return keys, nil
}

func collectKeys(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}
