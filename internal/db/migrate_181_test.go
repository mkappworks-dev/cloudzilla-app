package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewedSHAMigration_BackfillsOnceAndSkipsRequests(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	asked := seedNamedUser(t, d, "asked")
	var repoID, pullID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, owner).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, body, commit_sha) VALUES ($1, $2, $3, 'frank', 'approved', '', 'c1'), ($1, $2, $4, 'asked', 'requested', '', '')`, pullID, repoID, owner, asked)

	again := func() {
		t.Helper()
		testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '181'`)
		if err := db.Migrate(d); err != nil {
			t.Fatalf("migrate again: %v", err)
		}
	}
	reviewed := func() (sha string) {
		t.Helper()
		if err := d.QueryRow(`SELECT reviewed_sha FROM pull_reviews WHERE author_id = $1 AND reviewed_at IS NOT NULL`, owner).Scan(&sha); err != nil {
			t.Fatal(err)
		}
		return sha
	}
	again()
	if got := reviewed(); got != "c1" {
		t.Errorf("reviewed_sha = %q, want c1", got)
	}
	testutil.Exec(t, d, `UPDATE pull_reviews SET reviewed_sha = 'c2' WHERE author_id = $1`, owner)
	again()
	if got := reviewed(); got != "c2" {
		t.Errorf("a second run set reviewed_sha to %q, want c2 kept", got)
	}
	var requests int
	if err := d.QueryRow(`SELECT COUNT(*) FROM pull_reviews WHERE author_id = $1 AND reviewed_at IS NULL`, asked).Scan(&requests); err != nil || requests != 1 {
		t.Errorf("unreviewed requests = %d, %v; want 1", requests, err)
	}
}
