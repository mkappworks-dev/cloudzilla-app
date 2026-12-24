package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRunInputsMigration_LeavesExistingRunsWithout(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "gina")
	testutil.Exec(t, d, `ALTER TABLE workflow_runs DROP COLUMN inputs`)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '184'`)
	testutil.Exec(t, d, `WITH r AS (INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'gina', 'app') RETURNING id)
		INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, status)
		SELECT id, 1, 'p', 'n', '', 'workflow_dispatch', 'refs/heads/main', 'abc', 'success' FROM r`, owner)
	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM workflow_runs WHERE inputs IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Errorf("runs without inputs = %d, %v; want 1", n, err)
	}
}
