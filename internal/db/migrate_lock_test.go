package db_test

import (
	"sync"
	"testing"
	"testing/fstest"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRunMigrations_ConcurrentRuns_ApplyEachMigrationOnce(t *testing.T) {
	empty := testutil.OpenEmptyTestDB(t)
	migs := fstest.MapFS{
		"migrations/001_slow.sql": {Data: []byte(`SELECT pg_sleep(0.3); CREATE TABLE slow (id INT);`)},
	}

	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = db.RunMigrations(empty, migs)
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("run %d: %v", i, err)
		}
	}
	var recorded int
	if err := empty.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != 1 {
		t.Errorf("want 1 recorded migration, got %d", recorded)
	}
}

func TestRunMigrations_RecordFails_RollsTheMigrationBack(t *testing.T) {
	empty := testutil.OpenEmptyTestDB(t)
	// The migration records itself, so recording it again hits the primary key.
	migs := fstest.MapFS{
		"migrations/001_selfrecord.sql": {Data: []byte(`CREATE TABLE half (id INT);
INSERT INTO schema_migrations (version) VALUES ('001_selfrecord');`)},
	}

	if err := db.RunMigrations(empty, migs); err == nil {
		t.Fatal("want an error when the migration can't be recorded")
	}

	var exists bool
	if err := empty.QueryRow(`SELECT to_regclass('half') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Error("the migration's table must roll back with its failed record")
	}
}
