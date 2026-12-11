package store_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullReviewThreadStore_AWriteFromAnOlderBlobDoesNotOverwriteANewerOne(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)
	var pullID, threadID int64
	if err := db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		 VALUES ($1, 1, $2, 'p', 'open', 'feature', 'main') RETURNING id`, repoID, userID).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(
		`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, anchor_blob, started_by_id, started_by_name)
		 VALUES ($1, $2, 'a.go', 'right', 4, 'blob-a', $3, 'u') RETURNING id`, pullID, repoID, userID).Scan(&threadID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body) VALUES ($1, $2, $3, 'u', $4, 'x')`,
		pullID, repoID, userID, threadID); err != nil {
		t.Fatal(err)
	}
	s := store.NewPullReviewThreadStore(db)
	ctx := context.Background()

	if ok, err := s.Reanchor(ctx, threadID, "blob-a", "blob-c", 9); err != nil || !ok {
		t.Fatalf("newer write = %v, %v; want it applied", ok, err)
	}
	if ok, err := s.Reanchor(ctx, threadID, "blob-a", "blob-b", 5); err != nil || ok {
		t.Errorf("older reanchor = %v, %v; want it dropped", ok, err)
	}
	if ok, err := s.MarkOutdated(ctx, threadID, "blob-a"); err != nil || ok {
		t.Errorf("older outdated mark = %v, %v; want it dropped", ok, err)
	}

	got, err := s.GetByID(ctx, threadID, userID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != 9 || got.AnchorBlob != "blob-c" || got.OutdatedAt != nil {
		t.Errorf("thread = line %d, anchor %q, outdated %v; want the newer write intact", got.Line, got.AnchorBlob, got.OutdatedAt)
	}
}
