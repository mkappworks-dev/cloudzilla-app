package testutil

import (
	"database/sql"
	"testing"
)

func databaseOf(t *testing.T, db *sql.DB) (name string) {
	t.Helper()
	if err := db.QueryRow(`SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestParallel_OwnDatabaseWithItsSubtests(t *testing.T) {
	shared := databaseOf(t, OpenTestDB(t))
	var own string
	t.Run("group", func(t *testing.T) {
		t.Run("a", func(t *testing.T) {
			Parallel(t)
			own = databaseOf(t, OpenTestDB(t))
			t.Run("sub/test", func(t *testing.T) {
				if got := databaseOf(t, OpenTestDB(t)); got != own {
					t.Errorf("a subtest uses %s, want %s", got, own)
				}
				if got := databaseOf(t, OpenFreshTestDB(t)); got == own || got == shared {
					t.Errorf("a fresh database is %s", got)
				}
			})
		})
		t.Run("ab", func(t *testing.T) {
			if got := databaseOf(t, OpenTestDB(t)); got != shared {
				t.Errorf("a test beside it uses %s, want %s", got, shared)
			}
		})
	})
	if own == shared {
		t.Error("the parallel test shares the database of the package")
	}
	if got := databaseOf(t, OpenTestDB(t)); got != shared {
		t.Errorf("after it, the database is %s, want %s", got, shared)
	}
}

func TestOpenTestDB_ClosingOneLeavesTheOthers(t *testing.T) {
	a, b := OpenTestDB(t), OpenTestDB(t)
	databaseOf(t, a)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Ping(); err == nil {
		t.Error("a closed database still answers")
	}
	databaseOf(t, b)
	var jit string
	if err := b.QueryRow(`SHOW jit`).Scan(&jit); err != nil || jit != "off" {
		t.Errorf("jit = %q, %v", jit, err)
	}
}
