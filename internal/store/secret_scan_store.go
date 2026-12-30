package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type SecretScanStore struct{ db *sql.DB }

func NewSecretScanStore(db *sql.DB) *SecretScanStore { return &SecretScanStore{db: db} }

// ErrSecretScanLost means that the claim's lease ran out and another server took the repository.
var ErrSecretScanLost = errors.New("secret scan claim lost")

type SecretScanClaim struct {
	RepoID int64
	number int64
	// History is false when only a re-check of the open alerts is due.
	History bool
	Recheck bool
	// The changes this claim covers; one made later leaves another re-check due.
	Requested int64
	Progress  model.SecretScanProgress
}

// Claim takes the repository served longest ago, so one whose pushes keep queueing scans cannot starve the others. A
// failed scan carries its retry time in lease_until, so it is invisible until then. A scan queued while another is under
// way becomes rescan: starting over at once would keep a large repository that is queued often from ever reaching its end.
func (s *SecretScanStore) Claim(ctx context.Context, lease time.Duration) (c SecretScanClaim, ok bool, err error) {
	var position []byte
	err = s.db.QueryRowContext(ctx,
		`UPDATE repo_secret_scans SET claim = claim + 1, rescan = rescan OR (state = 'pending' AND scan_position IS NOT NULL),
		     state = CASE WHEN state = 'done' THEN 'done' ELSE 'running' END,
		     lease_until = NOW() + make_interval(secs => $1)
		 WHERE repo_id = (
		     SELECT ss.repo_id FROM repo_secret_scans ss JOIN repositories r ON r.id = ss.repo_id
		     WHERE (ss.state <> 'done' OR ss.recheck_requested > ss.recheck_done)
		       AND (ss.lease_until IS NULL OR ss.lease_until < NOW()) AND r.deleted_at IS NULL
		     ORDER BY GREATEST(ss.scanned_at, ss.rechecked_at) NULLS FIRST, ss.repo_id
		     LIMIT 1
		     FOR UPDATE OF ss SKIP LOCKED)
		 RETURNING repo_id, state = 'running', recheck_requested > recheck_done, recheck_requested, claim, scan_position,
		     scan_position IS NOT NULL AND incomplete`,
		lease.Seconds()).Scan(&c.RepoID, &c.History, &c.Recheck, &c.Requested, &c.number, &position, &c.Progress.Incomplete)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, fmt.Errorf("secret scan claim: %w", err)
	}
	if position != nil {
		if err := json.Unmarshal(position, &c.Progress.Next); err != nil {
			return c, false, fmt.Errorf("secret scan position: %w", err)
		}
	}
	return c, true, nil
}

func (s *SecretScanStore) FinishRecheck(ctx context.Context, c SecretScanClaim, closed int) error {
	return s.update(ctx, c, "re-check finish",
		`UPDATE repo_secret_scans SET recheck_done = $3, recheck_closed = $4, rechecked_at = NOW(),
		     lease_until = CASE WHEN $5 THEN lease_until END
		 WHERE repo_id = $1 AND claim = $2`, c.Requested, closed, c.History)
}

func (s *SecretScanStore) PostponeRecheck(ctx context.Context, c SecretScanClaim, retryAfter time.Duration) error {
	return s.update(ctx, c, "re-check postpone",
		`UPDATE repo_secret_scans SET lease_until = NOW() + make_interval(secs => $3) WHERE repo_id = $1 AND claim = $2`, retryAfter.Seconds())
}

// update runs a query whose $1 and $2 are the claim's repository and number.
func (s *SecretScanStore) update(ctx context.Context, c SecretScanClaim, what, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, append([]any{c.RepoID, c.number}, args...)...)
	if err != nil {
		return fmt.Errorf("secret %s: %w", what, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrSecretScanLost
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

// ScanAgain reports false when a scan is queued or running already.
func (s *SecretScanStore) ScanAgain(ctx context.Context, repoID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE repo_secret_scans SET state = 'pending', lease_until = CASE WHEN state <> 'failed' THEN lease_until END
		 WHERE repo_id = $1 AND state IN ('done','failed')`, repoID)
	if err != nil {
		return false, fmt.Errorf("secret scan again: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Save keeps the lease and records progress. scanned_at moves too, so that after a crash the other repositories go first.
func (s *SecretScanStore) Save(ctx context.Context, c SecretScanClaim, p model.SecretScanProgress, lease time.Duration) error {
	position, err := positionArg(p)
	if err != nil {
		return err
	}
	return s.update(ctx, c, "scan save",
		`UPDATE repo_secret_scans SET scan_position = $3, incomplete = $4, scanned_at = NOW(), lease_until = NOW() + make_interval(secs => $5)
		 WHERE repo_id = $1 AND claim = $2`, position, p.Incomplete, lease.Seconds())
}

// Pause gives up the lease of a scan that goes on in a later run.
func (s *SecretScanStore) Pause(ctx context.Context, c SecretScanClaim, p model.SecretScanProgress) error {
	position, err := positionArg(p)
	if err != nil {
		return err
	}
	return s.update(ctx, c, "scan pause",
		`UPDATE repo_secret_scans SET scan_position = $3, incomplete = $4, scanned_at = NOW(), lease_until = NULL, error = ''
		 WHERE repo_id = $1 AND claim = $2`, position, p.Incomplete)
}

func positionArg(p model.SecretScanProgress) (any, error) {
	if p.Next == nil {
		return nil, nil
	}
	b, err := json.Marshal(p.Next)
	if err != nil {
		return nil, fmt.Errorf("secret scan position: %w", err)
	}
	return string(b), nil
}

// A MarkPending that arrived during the scan keeps the row pending.
func (s *SecretScanStore) Finish(ctx context.Context, c SecretScanClaim, incomplete bool) error {
	return s.update(ctx, c, "scan finish",
		`UPDATE repo_secret_scans SET state = CASE WHEN state = 'pending' OR rescan THEN 'pending' ELSE 'done' END, rescan = FALSE,
		     scan_position = NULL, incomplete = $3, lease_until = NULL, scanned_at = NOW(), error = ''
		 WHERE repo_id = $1 AND claim = $2`, incomplete)
}

func (s *SecretScanStore) Fail(ctx context.Context, c SecretScanClaim, p model.SecretScanProgress, msg string, retryAfter time.Duration) error {
	position, err := positionArg(p)
	if err != nil {
		return err
	}
	return s.update(ctx, c, "scan fail",
		`UPDATE repo_secret_scans SET rescan = rescan OR (state = 'pending' AND $3::jsonb IS NOT NULL), state = 'failed', scan_position = $3,
		     incomplete = $4, error = $5, lease_until = NOW() + make_interval(secs => $6)
		 WHERE repo_id = $1 AND claim = $2`, position, p.Incomplete, msg, retryAfter.Seconds())
}

func (s *SecretScanStore) State(ctx context.Context, repoID int64) (model.SecretHistoryScan, error) {
	h := model.SecretHistoryScan{State: "done"}
	err := s.db.QueryRowContext(ctx, `SELECT state, incomplete, scanned_at FROM repo_secret_scans WHERE repo_id = $1`, repoID).
		Scan(&h.State, &h.Incomplete, &h.LastRun)
	if errors.Is(err, sql.ErrNoRows) {
		return h, nil
	}
	return h, err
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
