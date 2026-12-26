package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type SecretScanStore struct{ db *sql.DB }

func NewSecretScanStore(db *sql.DB) *SecretScanStore { return &SecretScanStore{db: db} }

type SecretScanClaim struct {
	RepoID int64
	// History is false when only a re-check of the open alerts is due.
	History bool
	Recheck bool
	// The changes this claim covers; one made later leaves another re-check due.
	Requested int64
}

// Claim takes the repository served longest ago, so one whose pushes keep queueing scans cannot starve the others. A
// failed scan carries its retry time in lease_until, so it is invisible until then.
func (s *SecretScanStore) Claim(ctx context.Context, lease time.Duration) (c SecretScanClaim, ok bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`UPDATE repo_secret_scans SET state = CASE WHEN state = 'done' THEN 'done' ELSE 'running' END,
		     lease_until = NOW() + make_interval(secs => $1)
		 WHERE repo_id = (
		     SELECT ss.repo_id FROM repo_secret_scans ss JOIN repositories r ON r.id = ss.repo_id
		     WHERE (ss.state <> 'done' OR ss.recheck_requested > ss.recheck_done)
		       AND (ss.lease_until IS NULL OR ss.lease_until < NOW()) AND r.deleted_at IS NULL
		     ORDER BY GREATEST(ss.scanned_at, ss.rechecked_at) NULLS FIRST, ss.repo_id
		     LIMIT 1
		     FOR UPDATE OF ss SKIP LOCKED)
		 RETURNING repo_id, state = 'running', recheck_requested > recheck_done, recheck_requested`,
		lease.Seconds()).Scan(&c.RepoID, &c.History, &c.Recheck, &c.Requested)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, fmt.Errorf("secret scan claim: %w", err)
	}
	return c, true, nil
}

func (s *SecretScanStore) FinishRecheck(ctx context.Context, c SecretScanClaim, closed int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repo_secret_scans SET recheck_done = $2, recheck_closed = $3, rechecked_at = NOW(),
		     lease_until = CASE WHEN $4 THEN lease_until END
		 WHERE repo_id = $1`, c.RepoID, c.Requested, closed, c.History)
	if err != nil {
		return fmt.Errorf("secret re-check finish: %w", err)
	}
	return nil
}

// PostponeRecheck ends a re-check's claim and leaves the re-check due.
func (s *SecretScanStore) PostponeRecheck(ctx context.Context, repoID int64, retryAfter time.Duration) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repo_secret_scans SET lease_until = NOW() + make_interval(secs => $2) WHERE repo_id = $1`, repoID, retryAfter.Seconds())
	if err != nil {
		return fmt.Errorf("secret re-check postpone: %w", err)
	}
	return nil
}

func (s *SecretScanStore) Recheck(ctx context.Context, repoID int64) (model.SecretRecheck, error) {
	var r model.SecretRecheck
	err := s.db.QueryRowContext(ctx,
		`SELECT recheck_requested > recheck_done, recheck_closed, rechecked_at FROM repo_secret_scans WHERE repo_id = $1`, repoID).
		Scan(&r.Pending, &r.Closed, &r.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	return r, err
}

func (s *SecretScanStore) RecheckProgress(ctx context.Context) (checked, total int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FILTER (WHERE ss.recheck_requested <= ss.recheck_done), COUNT(*)
		 FROM repo_secret_scans ss JOIN repositories r ON r.id = ss.repo_id WHERE r.deleted_at IS NULL`).Scan(&checked, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("secret re-check progress: %w", err)
	}
	return checked, total, nil
}

// A scan or re-check already running keeps its lease, finishes first and leaves the row pending.
func (s *SecretScanStore) MarkPending(ctx context.Context, repoID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO repo_secret_scans (repo_id) VALUES ($1)
		 ON CONFLICT (repo_id) DO UPDATE SET state = 'pending',
		     lease_until = CASE WHEN repo_secret_scans.state <> 'failed' THEN repo_secret_scans.lease_until END`, repoID)
	if err != nil {
		return fmt.Errorf("secret scan mark pending: %w", err)
	}
	return nil
}

// A MarkPending that arrived during the scan keeps the row pending.
func (s *SecretScanStore) Finish(ctx context.Context, repoID int64, incomplete bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repo_secret_scans SET state = CASE WHEN state = 'pending' THEN 'pending' ELSE 'done' END,
		     incomplete = $2, lease_until = NULL, scanned_at = NOW(), error = ''
		 WHERE repo_id = $1`, repoID, incomplete)
	if err != nil {
		return fmt.Errorf("secret scan finish: %w", err)
	}
	return nil
}

func (s *SecretScanStore) Fail(ctx context.Context, repoID int64, msg string, retryAfter time.Duration) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repo_secret_scans SET state = 'failed', error = $2, lease_until = NOW() + make_interval(secs => $3)
		 WHERE repo_id = $1`, repoID, msg, retryAfter.Seconds())
	if err != nil {
		return fmt.Errorf("secret scan fail: %w", err)
	}
	return nil
}

func (s *SecretScanStore) State(ctx context.Context, repoID int64) (state string, incomplete bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT state, incomplete FROM repo_secret_scans WHERE repo_id = $1`, repoID).Scan(&state, &incomplete)
	if errors.Is(err, sql.ErrNoRows) {
		return "done", false, nil
	}
	return state, incomplete, err
}

// HasLocation is false for an alert a rule change closed, so that Record is called and reopens it.
func (s *SecretScanStore) HasLocation(ctx context.Context, repoID int64, hash string, loc model.SecretSighting) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM secret_scan_alerts a JOIN secret_scan_locations l ON l.alert_id = a.id
		   WHERE a.repo_id = $1 AND a.secret_hash = $2 AND a.resolution IS DISTINCT FROM 'rule_changed' AND l.commit_sha = $3 AND l.file_path = $4 AND l.line_number = $5)`,
		repoID, hash, loc.CommitSHA, loc.FilePath, loc.Line).Scan(&found)
	return found, err
}
