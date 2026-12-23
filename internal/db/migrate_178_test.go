package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCommentRepliesMigration_RunsTwiceAndKeepsReplies(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	scan := func(q string, args ...any) (id int64) {
		t.Helper()
		if err := d.QueryRow(q, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	repoID := scan(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner)
	pullID := scan(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, owner)
	first := scan(`INSERT INTO comments (repo_id, pull_id, author_id, body, deleted_at) VALUES ($1, $2, $3, '', NOW()) RETURNING id`, repoID, pullID, owner)
	reply := scan(`INSERT INTO comments (repo_id, pull_id, author_id, body, parent_id) VALUES ($1, $2, $3, 'r', $4) RETURNING id`, repoID, pullID, owner, first)

	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '178'`)
	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
	if got := scan(`SELECT parent_id FROM comments WHERE id = $1`, reply); got != first {
		t.Errorf("parent = %d, want %d", got, first)
	}
	if got := scan(`SELECT COUNT(*) FROM comments WHERE deleted_at IS NOT NULL`); got != 1 {
		t.Errorf("%d deleted comments, want 1", got)
	}
}
