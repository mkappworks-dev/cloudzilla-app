package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CIActionSourceStore struct{ db txConn }

func NewCIActionSourceStore(db *sql.DB) *CIActionSourceStore {
	return &CIActionSourceStore{db: txConn{db}}
}

// Use marks the copy as used and returns it, or nil when there is none.
func (s *CIActionSourceStore) Use(ctx context.Context, host, path, sha string) (*model.CIActionSource, error) {
	a := model.CIActionSource{Host: host, Path: path, SHA: sha}
	err := s.db.QueryRowContext(ctx,
		`UPDATE ci_action_sources SET last_used_at = NOW() WHERE host = $1 AND path = $2 AND sha = $3
		 RETURNING id, size, storage_key`, host, path, sha).Scan(&a.ID, &a.Size, &a.StorageKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ci action source use: %w", err)
	}
	return &a, nil
}

func (s *CIActionSourceStore) Insert(ctx context.Context, a *model.CIActionSource) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO ci_action_sources (host, path, sha, size, storage_key) VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (host, path, sha) DO UPDATE SET size = EXCLUDED.size, last_used_at = NOW()`,
		a.Host, a.Path, a.SHA, a.Size, a.StorageKey)
	if err != nil {
		return fmt.Errorf("ci action source insert: %w", err)
	}
	return nil
}

func (s *CIActionSourceStore) Delete(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM ci_action_sources WHERE id = $1`, id)
	return err
}

func (s *CIActionSourceStore) DeleteUnused(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	keys, err := collectKeys(s.db.QueryContext(ctx,
		`DELETE FROM ci_action_sources WHERE id IN (SELECT id FROM ci_action_sources c WHERE last_used_at < $1
		     AND NOT EXISTS (SELECT 1 FROM workflow_run_sources s JOIN workflow_runs r ON r.id = s.run_id
		         WHERE s.host = c.host AND s.sha = c.sha AND regexp_replace(lower(s.owner || '/' || s.repo), '\.git$', '') = c.path
		           AND r.status IN ('waiting', 'queued', 'running'))
		     LIMIT $2)
		 RETURNING storage_key`, cutoff, limit))
	if err != nil {
		return nil, fmt.Errorf("ci action source expiry: %w", err)
	}
	return keys, nil
}
