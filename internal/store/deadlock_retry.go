package store

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

const deadlockAttempts = 3

func isDeadlock(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "40P01"
}

// retryDeadlock runs a whole transaction again when Postgres ended it to resolve a deadlock. Deleting an account, a
// repository or a conversation reaches rows in many tables, partly through cascades whose order Postgres chooses, so no
// lock order covers every pair of them.
// DECISION(deadlock-retry): run does nothing outside its transaction, since a second run would do it twice. Remove only
// with the retry.
func retryDeadlock(run func() error) error {
	return retryDeadlockUntilMoved(func() error { return nil }, func(moveDirs) error { return run() })
}

func retryDeadlockUntilMoved(move moveDirs, run func(moveDirs) error) error {
	moved := false
	once := func() error {
		moved = true
		return move()
	}
	for attempt := 1; ; attempt++ {
		err := run(once)
		if moved || attempt == deadlockAttempts || !isDeadlock(err) {
			return err
		}
	}
}
