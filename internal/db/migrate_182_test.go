package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullVisitsMigration_StartsOldAuthorsFromNowOnce(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	testutil.Exec(t, d, `WITH r AS (INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id)
		INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) SELECT id, 1, $1, 't', 'open', 'f', 'main' FROM r`, owner)
	again := func(want int) {
		t.Helper()
		testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '182'`)
		if err := db.Migrate(d); err != nil {
			t.Fatalf("migrate again: %v", err)
		}
		var visits int
		if err := d.QueryRow(`SELECT COUNT(*) FROM pull_visits WHERE user_id = $1`, owner).Scan(&visits); err != nil || visits != want {
			t.Errorf("%d visits, %v; want %d", visits, err, want)
		}
	}
	testutil.Exec(t, d, `DROP TABLE pull_visits`)
	again(1)
	testutil.Exec(t, d, `DELETE FROM pull_visits`)
	again(0)
}
