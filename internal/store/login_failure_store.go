package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LoginFailureStore counts failed sign-ins per submitted identifier.
type LoginFailureStore struct{ db *sql.DB }

func NewLoginFailureStore(db *sql.DB) *LoginFailureStore { return &LoginFailureStore{db: db} }

// LockedUntil returns when identifier's lockout ends, or the zero time when it isn't locked out.
func (s *LoginFailureStore) LockedUntil(ctx context.Context, identifier string) (time.Time, error) {
	var until time.Time
	err := s.db.QueryRowContext(ctx,
		`SELECT locked_until FROM login_failures WHERE identifier = $1 AND locked_until > NOW()`, identifier,
	).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("login failures locked until: %w", err)
	}
	return until, nil
}

// RecordFailure counts a failed sign-in and returns the failures in the current run, which restarts once decay has
// passed since the last one. It also drops rows idle for a day, so names that never sign in don't pile up.
func (s *LoginFailureStore) RecordFailure(ctx context.Context, identifier string, decay time.Duration) (int, error) {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM login_failures WHERE last_failed_at < NOW() - interval '1 day'
		   AND (locked_until IS NULL OR locked_until < NOW())`); err != nil {
		return 0, fmt.Errorf("login failures prune: %w", err)
	}
	var n int
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO login_failures (identifier, failures, last_failed_at) VALUES ($1, 1, NOW())
		 ON CONFLICT (identifier) DO UPDATE SET
		   failures = CASE WHEN login_failures.last_failed_at <= NOW() - make_interval(secs => $2)
		                   THEN 1 ELSE login_failures.failures + 1 END,
		   last_failed_at = NOW()
		 RETURNING failures`,
		identifier, decay.Seconds(),
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("login failures record: %w", err)
	}
	return n, nil
}

// Lock refuses identifier's sign-ins for d.
func (s *LoginFailureStore) Lock(ctx context.Context, identifier string, d time.Duration) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE login_failures SET locked_until = NOW() + make_interval(secs => $2) WHERE identifier = $1`,
		identifier, d.Seconds()); err != nil {
		return fmt.Errorf("login failures lock: %w", err)
	}
	return nil
}

// Reset forgets identifier's failures.
func (s *LoginFailureStore) Reset(ctx context.Context, identifier string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_failures WHERE identifier = $1`, identifier); err != nil {
		return fmt.Errorf("login failures reset: %w", err)
	}
	return nil
}
