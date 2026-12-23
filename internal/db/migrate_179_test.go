package db_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewSummariesMigration_CopiesEachSummaryOnce(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	var repoID, pullID int64
	owner := seedNamedUser(t, d, "frank")
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, owner).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	for i, r := range []struct{ state, body, submitted string }{
		{"approved", "nice", "2026-01-02"},
		{"dismissed", "not yet", "2026-01-03"},
		{"commented", "undated", ""},
		{"approved", "", "2026-01-04"},
		{"approved", " \n", "2026-01-05"},
		{"requested", "", ""},
	} {
		name := fmt.Sprintf("reviewer%d", i)
		testutil.Exec(t, d, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, body, submitted_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::timestamptz, '2026-01-01')`, pullID, repoID, seedNamedUser(t, d, name), name, r.state, r.body, r.submitted)
	}

	for run := range 2 {
		testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '179'`)
		if err := db.Migrate(d); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		rows, err := d.Query(`SELECT c.author_name || ' ' || c.review_state || ' ' || c.body || ' ' || c.created_at::date
			FROM comments c JOIN pull_reviews r ON r.id = c.review_id AND r.author_id = c.author_id AND r.pull_id = c.pull_id AND r.repo_id = c.repo_id
			ORDER BY c.author_name`)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
		want := []string{
			"reviewer0 approved nice 2026-01-02",
			"reviewer1 changes_requested not yet 2026-01-03",
			"reviewer2 commented undated 2026-01-01",
		}
		if !slices.Equal(got, want) {
			t.Errorf("run %d: %q, want %q", run+1, got, want)
		}
	}
}
