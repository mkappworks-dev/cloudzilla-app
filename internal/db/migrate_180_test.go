package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCommentResolutionMigration_RunsTwiceAndKeepsResolutions(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	var repoID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `WITH p AS (INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id)
		INSERT INTO comments (repo_id, pull_id, author_id, body, resolved_by_id, resolved_by_name, resolved_at) SELECT $1, id, $2, 'c', $2, 'frank', NOW() FROM p`, repoID, owner)

	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '180'`)
	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
	var resolved int
	if err := d.QueryRow(`SELECT COUNT(*) FROM comments WHERE resolved_by_id = $1 AND resolved_by_name = 'frank' AND resolved_at IS NOT NULL`, owner).Scan(&resolved); err != nil {
		t.Fatal(err)
	}
	if resolved != 1 {
		t.Errorf("%d resolved comments, want 1", resolved)
	}
}
