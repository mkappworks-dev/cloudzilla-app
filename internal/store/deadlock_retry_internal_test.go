package store

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRetryDeadlock(t *testing.T) {
	deadlock := fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "40P01"})
	other := errors.New("other")
	for _, tc := range []struct {
		name        string
		moves       bool
		results     []error
		runs, moved int
		want        error
	}{
		{"works at once", true, []error{nil}, 1, 1, nil},
		{"works the second time", false, []error{deadlock, nil}, 2, 0, nil},
		{"gives up", false, []error{deadlock, deadlock, deadlock, nil}, 3, 0, deadlock},
		{"another error", false, []error{other, nil}, 1, 0, other},
		{"after a move", true, []error{deadlock, nil}, 1, 1, deadlock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs, moved := 0, 0
			err := retryDeadlockUntilMoved(func() error { moved++; return nil }, func(move moveDirs) error {
				runs++
				if tc.moves {
					_ = move()
				}
				return tc.results[runs-1]
			})
			if !errors.Is(err, tc.want) || runs != tc.runs || moved != tc.moved {
				t.Errorf("%v after %d runs and %d moves", err, runs, moved)
			}
		})
	}
}
