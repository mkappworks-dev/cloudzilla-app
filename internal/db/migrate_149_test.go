package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewThreadsMigration_BackfillsOneThreadPerCommentStack(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	alice, bob := seedNamedUser(t, d, "alice"), seedNamedUser(t, d, "bob")
	var repoID, pullID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'alice', 'app') RETURNING id`, alice).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, alice).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `DROP TABLE pull_line_comments CASCADE`)
	testutil.Exec(t, d, `DROP TABLE pull_review_threads CASCADE`)
	testutil.Exec(t, d, `CREATE TABLE pull_line_comments (
		id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
		pull_id BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
		repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
		author_id BIGINT NOT NULL REFERENCES users(id),
		author_name TEXT NOT NULL DEFAULT '',
		path TEXT NOT NULL,
		diff_side TEXT NOT NULL DEFAULT 'right',
		line INTEGER NOT NULL,
		body TEXT NOT NULL,
		is_suggestion BOOLEAN NOT NULL DEFAULT false,
		suggestion_body TEXT NOT NULL DEFAULT '',
		applied_at TIMESTAMPTZ,
		applied_sha TEXT NOT NULL DEFAULT '',
		applied_by_id BIGINT REFERENCES users(id),
		applied_by TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version >= '149'`)
	insert := func(author int64, name, path, side string, line int, body, at string) {
		testutil.Exec(t, d, `INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, path, diff_side, line, body, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, pullID, repoID, author, name, path, side, line, body, at)
	}
	// One stack of two on a.go:3 (bob wrote the first), the same line on the left side, and another line.
	insert(alice, "alice", "a.go", "right", 3, "reply", "2026-01-02")
	insert(bob, "bob", "a.go", "right", 3, "starter", "2026-01-01")
	insert(alice, "alice", "a.go", "left", 3, "left", "2026-01-03")
	insert(alice, "alice", "b.go", "right", 1, "other", "2026-01-04")

	if err := db.Migrate(d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var threads int
	if err := d.QueryRow(`SELECT COUNT(*) FROM pull_review_threads`).Scan(&threads); err != nil || threads != 3 {
		t.Fatalf("threads = %d, %v; want 3", threads, err)
	}
	var starterID int64
	var starterName, anchor string
	err := d.QueryRow(`SELECT t.started_by_id, t.started_by_name, t.anchor_blob FROM pull_review_threads t
		JOIN pull_line_comments c ON c.thread_id = t.id WHERE c.body = 'reply'`).Scan(&starterID, &starterName, &anchor)
	if err != nil {
		t.Fatal(err)
	}
	if starterID != bob || starterName != "bob" || anchor != "" {
		t.Errorf("thread of the stack = starter (%d, %q), anchor %q; want bob from the earliest comment and no anchor", starterID, starterName, anchor)
	}
	var shared int
	if err := d.QueryRow(`SELECT COUNT(DISTINCT thread_id) FROM pull_line_comments WHERE body IN ('reply', 'starter')`).Scan(&shared); err != nil || shared != 1 {
		t.Errorf("the stack's comments are in %d threads, %v; want 1", shared, err)
	}
	var path, side string
	var line int
	if err := d.QueryRow(`SELECT t.path, t.diff_side, t.line FROM pull_review_threads t JOIN pull_line_comments c ON c.thread_id = t.id WHERE c.body = 'left'`).Scan(&path, &side, &line); err != nil {
		t.Fatal(err)
	}
	if path != "a.go" || side != "left" || line != 3 {
		t.Errorf("left thread at %s:%d on %s, want a.go:3 on left", path, line, side)
	}
	for _, col := range []string{"path", "diff_side", "line"} {
		if _, err := d.Exec(`SELECT ` + col + ` FROM pull_line_comments LIMIT 1`); err == nil {
			t.Errorf("pull_line_comments.%s must be dropped", col)
		}
	}
}

func TestReviewThreadsMigration_DeletingAThreadDeletesItsComments(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	alice := seedNamedUser(t, d, "alice")
	var repoID, pullID, threadID int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'alice', 'app') RETURNING id`, alice).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'open', 'f', 'main') RETURNING id`, repoID, alice).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`INSERT INTO pull_review_threads (pull_id, repo_id, path, line, started_by_id) VALUES ($1, $2, 'a.go', 1, $3) RETURNING id`, pullID, repoID, alice).Scan(&threadID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, d, `INSERT INTO pull_line_comments (pull_id, repo_id, author_id, thread_id, body) VALUES ($1, $2, $3, $4, 'x')`, pullID, repoID, alice, threadID)
	testutil.Exec(t, d, `DELETE FROM pull_review_threads WHERE id = $1`, threadID)

	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM pull_line_comments`).Scan(&n); err != nil || n != 0 {
		t.Errorf("comments left = %d, %v; want the cascade to remove them", n, err)
	}
	if _, err := d.Exec(`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, body) VALUES ($1, $2, $3, 'x')`, pullID, repoID, alice); err == nil {
		t.Error("a comment without a thread must be refused")
	}
}
