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

// LoginLockout is the lockout an attempt past Free starts: First, doubling with each further attempt, up to Ceiling.
type LoginLockout struct {
	Free           int
	First, Ceiling time.Duration
}

// For is the lockout the nth attempt of a run starts, 0 within the free ones. ClaimAttempt computes the same in SQL.
func (l LoginLockout) For(n int) time.Duration {
	if n <= l.Free {
		return 0
	}
	return min(l.First<<min(n-l.Free-1, 10), l.Ceiling)
}

// ClaimAttempt counts a sign-in attempt before its password is checked and returns its number in the current run,
// which restarts once decay has passed since the last attempt. An attempt past lockout.Free locks identifier in the
// same statement, so concurrent attempts can't overrun the budget. It returns 0 and counts nothing while identifier
// is locked out. It also drops rows idle for a day, so names that never sign in don't pile up.
func (s *LoginFailureStore) ClaimAttempt(ctx context.Context, identifier string, decay time.Duration, lockout LoginLockout) (int, error) {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM login_failures WHERE last_failed_at < NOW() - interval '1 day'
		   AND (locked_until IS NULL OR locked_until < NOW())`); err != nil {
		return 0, fmt.Errorf("login failures prune: %w", err)
	}
	const next = `(CASE WHEN login_failures.last_failed_at <= NOW() - make_interval(secs => $2)
	                    THEN 1 ELSE login_failures.failures + 1 END)`
	var n int
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO login_failures (identifier, failures, last_failed_at) VALUES ($1, 1, NOW())
		 ON CONFLICT (identifier) DO UPDATE SET
		   failures = `+next+`,
		   last_failed_at = NOW(),
		   locked_until = CASE WHEN `+next+` > $3
		     THEN NOW() + make_interval(secs => LEAST($4 * power(2, LEAST(`+next+` - $3 - 1, 10)), $5))
		     ELSE NULL END
		 WHERE login_failures.locked_until IS NULL OR login_failures.locked_until <= NOW()
		 RETURNING failures`,
		identifier, decay.Seconds(), lockout.Free, lockout.First.Seconds(), lockout.Ceiling.Seconds(),
	).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("login failures claim: %w", err)
	}
	return n, nil
}

// Reset forgets identifier's failures.
func (s *LoginFailureStore) Reset(ctx context.Context, identifier string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_failures WHERE identifier = $1`, identifier); err != nil {
		return fmt.Errorf("login failures reset: %w", err)
	}
	return nil
}
