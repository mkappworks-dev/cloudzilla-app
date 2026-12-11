package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewRequestedMigration_RewritesPendingRows(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	var repoID, pullID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, owner).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '148'`)
	testutil.Exec(t, d, `ALTER TABLE pull_reviews DROP CONSTRAINT pull_reviews_state_check`)
	testutil.Exec(t, d, `ALTER TABLE pull_reviews ADD CONSTRAINT pull_reviews_state_check
		CHECK (state IN ('approved', 'changes_requested', 'commented', 'pending', 'dismissed'))`)
	testutil.Exec(t, d, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state) VALUES ($1, $2, $3, 'frank', 'pending')`, pullID, repoID, owner)

	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var state string
	if err := d.QueryRow(`SELECT state FROM pull_reviews WHERE pull_id = $1`, pullID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "requested" {
		t.Errorf("state = %q, want requested", state)
	}
	if _, err := d.Exec(`UPDATE pull_reviews SET state = 'pending' WHERE pull_id = $1`, pullID); err == nil {
		t.Error("the check constraint must refuse pending")
	}
}
