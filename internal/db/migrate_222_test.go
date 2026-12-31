package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestResumeSecretScansMigration_QueuesOnlyTheIncompleteOnes(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "heidi")
	want := map[string]string{"cut-off": "pending", "whole": "done", "broken": "failed"}
	for name, state := range map[string]string{"cut-off": "done", "whole": "done", "broken": "failed"} {
		var repo int64
		if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'heidi', $2) RETURNING id`, owner, name).Scan(&repo); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, d, `UPDATE repo_secret_scans SET state = $2, incomplete = $3 WHERE repo_id = $1`, repo, state, name != "whole")
	}
	testutil.Exec(t, d, `ALTER TABLE repo_secret_scans DROP COLUMN scan_position, DROP COLUMN rescan, DROP COLUMN claim`)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version = '222_resume_secret_scans'`)
	if err := db.Migrate(d); err != nil {
		t.Fatal(err)
	}
	for name, state := range want {
		var got string
		if err := d.QueryRow(`SELECT s.state FROM repo_secret_scans s JOIN repositories r ON r.id = s.repo_id WHERE r.name = $1`, name).Scan(&got); err != nil || got != state {
			t.Errorf("%s: state = %q, want %q (%v)", name, got, state, err)
		}
	}
}
