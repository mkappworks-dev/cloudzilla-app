package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullFileViewsMigration_RerunsAndCascades(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	alice := seedNamedUser(t, d, "alice")
	var repoID, pullID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'alice', 'app') RETURNING id`, alice).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, alice).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `INSERT INTO pull_file_views (user_id, pull_id, path, blob_sha) VALUES ($1, $2, 'a.go', 'abc')`, alice, pullID)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '151'`)

	if err := db.Migrate(d); err != nil {
		t.Fatalf("re-run over an existing table: %v", err)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM pull_file_views`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows after re-run = %d, %v; want the mark kept", n, err)
	}
	if _, err := d.Exec(`INSERT INTO pull_file_views (user_id, pull_id, path, blob_sha) VALUES ($1, $2, 'a.go', 'def')`, alice, pullID); err == nil {
		t.Error("a second mark for one user, pull and path must be refused")
	}
	testutil.Exec(t, d, `DELETE FROM pull_requests WHERE id = $1`, pullID)
	if err := d.QueryRow(`SELECT COUNT(*) FROM pull_file_views`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows after the pull request is deleted = %d, %v; want the cascade to remove them", n, err)
	}
}
