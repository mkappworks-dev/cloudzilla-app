package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"
)

const (
	ownerLockMinPause = 10 * time.Millisecond
	ownerLockMaxPause = 250 * time.Millisecond
)

type AvatarStore struct{ db txConn }

func NewAvatarStore(db *sql.DB) *AvatarStore { return &AvatarStore{db: txConn{db}} }

// Object writes and deletes happen outside the database, so the row lock alone can't order two changes to one avatar.
// A busy lock is polled, because a call waiting inside Postgres would hold a pool connection the whole time.
// fn must use its own ctx, which puts every store with a txConn on the lock's transaction.
func (s *AvatarStore) WithOwnerLock(ctx context.Context, owner string, fn func(ctx context.Context) error) error {
	for pause := ownerLockMinPause; ; pause = min(pause*2, ownerLockMaxPause) {
		locked, err := s.tryOwnerLock(ctx, owner, fn)
		if locked || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("avatar lock: %w", ctx.Err())
		case <-time.After(pause/2 + rand.N(pause/2)):
		}
	}
}

func (s *AvatarStore) tryOwnerLock(ctx context.Context, owner string, fn func(ctx context.Context) error) (locked bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("avatar lock begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('avatar'), hashtext($1))`, owner).Scan(&locked); err != nil {
		return false, fmt.Errorf("avatar lock: %w", err)
	}
	if !locked {
		return false, nil
	}
	txCtx, open := withTx(ctx, tx)
	defer open.tx.Store(nil)
	if err := fn(txCtx); err != nil {
		return true, err
	}
	return true, tx.Commit()
}

// kind is "user" or "org".
func (s *AvatarStore) KeyInUse(ctx context.Context, kind string, id int64, key string) (bool, error) {
	table := "users"
	if kind == "org" {
		table = "organizations"
	}
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id = $1 AND avatar_key = $2`, id, key).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("avatar key in use: %w", err)
	}
	return true, nil
}
