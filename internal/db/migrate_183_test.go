package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewedBaseMigration_KeepsRecordedBases(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	testutil.Exec(t, d, `WITH r AS (INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id),
		p AS (INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) SELECT id, 1, $1, 't', 'open', 'f', 'main' FROM r RETURNING id, repo_id)
		INSERT INTO pull_reviews (repo_id, pull_id, author_id, author_name, state, reviewed_base_sha) SELECT repo_id, id, $1, 'frank', 'approved', 'abc' FROM p`, owner)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '183'`)
	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
	var base string
	if err := d.QueryRow(`SELECT reviewed_base_sha FROM pull_reviews WHERE author_id = $1`, owner).Scan(&base); err != nil || base != "abc" {
		t.Errorf("reviewed_base_sha = %q, %v; want abc", base, err)
	}
}
