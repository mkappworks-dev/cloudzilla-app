package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrPushMirrorLimit means the repo already has the most push mirrors it may.
var ErrPushMirrorLimit = errors.New("push mirror limit reached")

// PushMirrorStore persists push mirrors. Schedule times come from the
// database's clock, as for MirrorStore.
type PushMirrorStore struct {
	db *sql.DB
}

func NewPushMirrorStore(database *sql.DB) *PushMirrorStore {
	return &PushMirrorStore{db: database}
}

const pushMirrorCols = `m.id, m.repo_id, m.remote_url, m.auth_username, m.auth_token_enc, m.keep_divergent_refs,
	m.sync_on_push, m.interval_seconds, m.next_sync_at, m.lease_until, m.last_sync_at, m.last_success_at, m.last_error,
	m.consecutive_failures, m.created_by, m.created_at, m.updated_at, r.owner_name, r.name`

func scanPushMirror(row interface{ Scan(...any) error }) (*model.PushMirror, error) {
	var m model.PushMirror
	var intervalSecs int64
	var lease, lastSync, lastSuccess sql.NullTime
	if err := row.Scan(&m.ID, &m.RepoID, &m.RemoteURL, &m.AuthUsername, &m.AuthTokenEnc, &m.KeepDivergentRefs,
		&m.SyncOnPush, &intervalSecs, &m.NextSyncAt, &lease, &lastSync, &lastSuccess, &m.LastError,
		&m.ConsecutiveFailures, zeroIfNull{&m.CreatedBy}, &m.CreatedAt, &m.UpdatedAt, &m.OwnerName, &m.RepoName); err != nil {
		return nil, err
	}
	m.Interval = time.Duration(intervalSecs) * time.Second
	m.LeaseUntil = timePtr(lease)
	m.LastSyncAt = timePtr(lastSync)
	m.LastSuccessAt = timePtr(lastSuccess)
	return &m, nil
}

// Create inserts m, due at once, unless the repo already has limit push mirrors (ErrPushMirrorLimit).
func (s *PushMirrorStore) Create(ctx context.Context, m *model.PushMirror, limit int) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO push_mirrors (repo_id, remote_url, auth_username, auth_token_enc, keep_divergent_refs, sync_on_push,
		                           interval_seconds, next_sync_at, created_by)
		 SELECT $1, $2, $3, $4, $5, $6, $7::int, NOW(), $8
		 WHERE (SELECT COUNT(*) FROM push_mirrors WHERE repo_id = $1) < $9
		 RETURNING id, next_sync_at, created_at, updated_at`,
		m.RepoID, m.RemoteURL, m.AuthUsername, m.AuthTokenEnc, m.KeepDivergentRefs, m.SyncOnPush,
		int64(m.Interval/time.Second), nullID(m.CreatedBy), limit,
	).Scan(&m.ID, &m.NextSyncAt, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPushMirrorLimit
	}
	if err != nil {
		return fmt.Errorf("push mirror create: %w", err)
	}
	return nil
}

// Get wraps sql.ErrNoRows when repoID has no push mirror id.
func (s *PushMirrorStore) Get(ctx context.Context, repoID, id int64) (*model.PushMirror, error) {
	m, err := scanPushMirror(s.db.QueryRowContext(ctx,
		`SELECT `+pushMirrorCols+` FROM push_mirrors m JOIN repositories r ON r.id = m.repo_id
		 WHERE m.repo_id = $1 AND m.id = $2`, repoID, id))
	if err != nil {
		return nil, fmt.Errorf("push mirror get: %w", err)
	}
	return m, nil
}

func (s *PushMirrorStore) ListByRepo(ctx context.Context, repoID int64) ([]model.PushMirror, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+pushMirrorCols+` FROM push_mirrors m JOIN repositories r ON r.id = m.repo_id
		 WHERE m.repo_id = $1 ORDER BY m.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("push mirror list: %w", err)
	}
	defer rows.Close()
	var out []model.PushMirror
	for rows.Next() {
		m, err := scanPushMirror(rows)
		if err != nil {
			return nil, fmt.Errorf("push mirror list scan: %w", err)
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// Update saves the remote, credentials and options, and reschedules per sched.
func (s *PushMirrorStore) Update(ctx context.Context, m *model.PushMirror, sched MirrorSchedule) error {
	err := s.db.QueryRowContext(ctx,
		`UPDATE push_mirrors SET remote_url = $3, auth_username = $4, auth_token_enc = $5, keep_divergent_refs = $6,
		        sync_on_push = $7, interval_seconds = $8::int,
		        next_sync_at = CASE $9::int
		            WHEN 1 THEN NOW()
		            WHEN 2 THEN GREATEST(NOW(), COALESCE(last_sync_at, NOW()) + make_interval(secs => $8::int))
		            ELSE next_sync_at END,
		        requested_at = CASE WHEN $9::int = 1 THEN NOW() ELSE requested_at END,
		        updated_at = NOW()
		 WHERE repo_id = $1 AND id = $2
		 RETURNING next_sync_at`,
		m.RepoID, m.ID, m.RemoteURL, m.AuthUsername, m.AuthTokenEnc, m.KeepDivergentRefs, m.SyncOnPush,
		int64(m.Interval/time.Second), int(sched)).Scan(&m.NextSyncAt)
	if err != nil {
		return fmt.Errorf("push mirror update: %w", err)
	}
	return nil
}

// Delete reports whether a row was removed.
func (s *PushMirrorStore) Delete(ctx context.Context, repoID, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM push_mirrors WHERE repo_id = $1 AND id = $2`, repoID, id)
	if err != nil {
		return false, fmt.Errorf("push mirror delete: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkDue makes one mirror due now; a sync already holding the lease runs on and the mirror stays due after it.
func (s *PushMirrorStore) MarkDue(ctx context.Context, repoID, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE push_mirrors SET next_sync_at = NOW(), requested_at = NOW() WHERE repo_id = $1 AND id = $2`, repoID, id)
	if err != nil {
		return false, fmt.Errorf("push mirror mark due: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkDueOnPush makes the repo's sync_on_push mirrors due and returns how many there were.
func (s *PushMirrorStore) MarkDueOnPush(ctx context.Context, repoID int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE push_mirrors SET next_sync_at = NOW(), requested_at = NOW() WHERE repo_id = $1 AND sync_on_push`, repoID)
	if err != nil {
		return 0, fmt.Errorf("push mirror mark due on push: %w", err)
	}
	return res.RowsAffected()
}

// ReleaseLease gives up a claim without recording a result, leaving the mirror due, for a sync cut short by shutdown.
func (s *PushMirrorStore) ReleaseLease(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE push_mirrors SET lease_until = NULL, next_sync_at = NOW() WHERE id = $1`, id); err != nil {
		return fmt.Errorf("push mirror release lease: %w", err)
	}
	return nil
}

// ClaimDue leases up to limit due mirrors of live repos. A leased row is
// invisible to other claims until the lease ends. Archived repos still sync:
// the remote is a backup that should hold their final state.
func (s *PushMirrorStore) ClaimDue(ctx context.Context, limit int, lease time.Duration) ([]model.PushMirror, error) {
	rows, err := s.db.QueryContext(ctx,
		`UPDATE push_mirrors m SET lease_until = NOW() + make_interval(secs => $2), claimed_at = NOW()
		 FROM repositories r
		 WHERE r.id = m.repo_id AND m.id IN (
		     SELECT dm.id FROM push_mirrors dm JOIN repositories dr ON dr.id = dm.repo_id
		     WHERE dm.next_sync_at <= NOW() AND (dm.lease_until IS NULL OR dm.lease_until < NOW())
		       AND dr.deleted_at IS NULL
		     ORDER BY dm.next_sync_at
		     LIMIT $1
		     FOR UPDATE OF dm SKIP LOCKED)
		 RETURNING `+pushMirrorCols,
		limit, lease.Seconds())
	if err != nil {
		return nil, fmt.Errorf("push mirror claim due: %w", err)
	}
	defer rows.Close()
	var claimed []model.PushMirror
	for rows.Next() {
		m, err := scanPushMirror(rows)
		if err != nil {
			return nil, fmt.Errorf("push mirror claim due: %w", err)
		}
		claimed = append(claimed, *m)
	}
	return claimed, rows.Err()
}

// RecordSuccess stores note, such as "2 refs diverged: a, b", as last_error without counting a failure.
func (s *PushMirrorStore) RecordSuccess(ctx context.Context, id int64, note string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE push_mirrors SET last_sync_at = NOW(), last_success_at = NOW(), last_error = $2, consecutive_failures = 0,
		        next_sync_at = CASE WHEN `+requestedSinceClaim+` THEN NOW() ELSE NOW() + make_interval(secs => interval_seconds) END,
		        lease_until = NULL, updated_at = NOW()
		 WHERE id = $1`, id, note)
	if err != nil {
		return fmt.Errorf("push mirror record success: %w", err)
	}
	return nil
}

// RecordFailure backs off as MirrorStore.RecordFailure does and returns the failure count.
func (s *PushMirrorStore) RecordFailure(ctx context.Context, id int64, msg string) (int, error) {
	var failures int
	err := s.db.QueryRowContext(ctx,
		`UPDATE push_mirrors SET last_sync_at = NOW(), last_error = $2, consecutive_failures = consecutive_failures + 1,
		        next_sync_at = CASE WHEN `+requestedSinceClaim+` THEN NOW() ELSE NOW() + make_interval(secs => GREATEST(interval_seconds,
		            LEAST(interval_seconds * power(2, LEAST(consecutive_failures, 20)), 86400))) END,
		        lease_until = NULL, updated_at = NOW()
		 WHERE id = $1
		 RETURNING consecutive_failures`, id, msg).Scan(&failures)
	if err != nil {
		return 0, fmt.Errorf("push mirror record failure: %w", err)
	}
	return failures, nil
}
