package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var (
	blobA = strings.Repeat("a", 40)
	blobB = strings.Repeat("b", 40)
)

func TestFileViewBlob_DeletedFileUsesItsOldBlob(t *testing.T) {
	deleted := service.FileDiff{OldPath: "gone.go", IsDelete: true, OldBlob: plumbing.NewHash(blobA)}
	if got := service.FileViewBlob(deleted); got != blobA {
		t.Errorf("deleted file blob = %q, want the old blob %q", got, blobA)
	}
	changed := service.FileDiff{NewPath: "a.go", OldBlob: plumbing.NewHash(blobA), NewBlob: plumbing.NewHash(blobB)}
	if got := service.FileViewBlob(changed); got != blobB {
		t.Errorf("changed file blob = %q, want the new blob %q", got, blobB)
	}
	if got := service.FileViewBlob(service.FileDiff{NewPath: "sub"}); got != "" {
		t.Errorf("file with no blob = %q, want empty", got)
	}
}

func TestFileViewStateOf(t *testing.T) {
	f := service.FileDiff{NewPath: "a.go", NewBlob: plumbing.NewHash(blobA)}
	deleted := service.FileDiff{OldPath: "gone.go", IsDelete: true, OldBlob: plumbing.NewHash(blobA)}
	tests := []struct {
		name  string
		file  service.FileDiff
		marks map[string]string
		want  service.FileViewState
	}{
		{"no mark", f, map[string]string{}, service.FileUnmarked},
		{"same blob stays viewed, as after a rebase", f, map[string]string{"a.go": blobA}, service.FileViewed},
		{"a later blob is changed", f, map[string]string{"a.go": blobB}, service.FileChanged},
		{"deleted file viewed by its old blob", deleted, map[string]string{"gone.go": blobA}, service.FileViewed},
		{"mark on another path is ignored", f, map[string]string{"other.go": blobA}, service.FileUnmarked},
	}
	for _, tt := range tests {
		if got := service.FileViewStateOf(tt.file, tt.marks); got != tt.want {
			t.Errorf("%s: state = %v, want %v", tt.name, got, tt.want)
		}
	}
}

type fileViewEnv struct {
	svc         *service.PullFileViewService
	owner, repo string
	pullID      int64
	userID      int64
	ctx         context.Context
}

func newFileViewEnv(t *testing.T) fileViewEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, owner, suffix)
	e := fileViewEnv{owner: owner, repo: "testrepo_" + suffix, ctx: context.Background(), userID: testutil.SeedUser(t, db, suffix+"_rv")}
	if err := db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		 VALUES ($1, 1, $2, 'p', 'merged', 'feature', 'main') RETURNING id`, repoID, ownerID).Scan(&e.pullID); err != nil {
		t.Fatal(err)
	}
	e.svc = service.NewPullFileViewService(store.NewPullFileViewStore(db), store.NewPullStore(db), store.NewRepoStore(db))
	return e
}

func TestPullFileViewService_MarkStoresTheSentBlob(t *testing.T) {
	e := newFileViewEnv(t)
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 1, e.userID, "a.go", blobA); err != nil {
		t.Fatalf("Mark on a merged pull request: %v", err)
	}
	// A stale page sends the blob it rendered: the mark keeps that blob, so the newer content shows as changed.
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 1, e.userID, "b.go", blobA); err != nil {
		t.Fatal(err)
	}
	marks, err := e.svc.Marks(e.ctx, e.pullID, e.userID)
	if err != nil || marks["a.go"] != blobA || marks["b.go"] != blobA {
		t.Fatalf("marks = %v, %v", marks, err)
	}
	newer := service.FileDiff{NewPath: "b.go", NewBlob: plumbing.NewHash(blobB)}
	if got := service.FileViewStateOf(newer, marks); got != service.FileChanged {
		t.Errorf("newer content after a stale tick = %v, want changed", got)
	}
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 1, e.userID, "a.go", blobB); err != nil {
		t.Fatal(err)
	}
	if marks, _ = e.svc.Marks(e.ctx, e.pullID, e.userID); marks["a.go"] != blobB {
		t.Errorf("re-marking kept %q, want the latest blob", marks["a.go"])
	}
}

func TestPullFileViewService_UnmarkAndValidation(t *testing.T) {
	e := newFileViewEnv(t)
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 1, e.userID, "a.go", "not-a-hash"); !errors.Is(err, service.ErrInvalidBlob) {
		t.Errorf("Mark with a bad blob = %v, want ErrInvalidBlob", err)
	}
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 2, e.userID, "a.go", blobA); err == nil {
		t.Error("Mark on a missing pull request must fail")
	}
	if err := e.svc.Mark(e.ctx, e.owner, e.repo, 1, e.userID, "a.go", blobA); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unmark(e.ctx, e.owner, e.repo, 1, e.userID, "a.go"); err != nil {
		t.Fatal(err)
	}
	if marks, _ := e.svc.Marks(e.ctx, e.pullID, e.userID); len(marks) != 0 {
		t.Errorf("marks after Unmark = %v", marks)
	}
}

func TestUserService_DeleteUser_RemovesFileViews(t *testing.T) {
	env := newRepoDirsEnv(t)
	ctx := context.Background()
	ownerID, _ := env.seedUser(t)
	viewerID, _ := env.seedUser(t)
	repoID := env.insertID(t, `INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'o', 'r') RETURNING id`, ownerID)
	pullID := env.seedPull(t, repoID, ownerID)
	env.insertID(t, `INSERT INTO pull_file_views (user_id, pull_id, path, blob_sha) VALUES ($1, $2, 'a.go', $3) RETURNING 1`, viewerID, pullID, blobA)

	if err := env.users().DeleteUser(ctx, viewerID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	var n int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM pull_file_views WHERE pull_id = $1`, pullID).Scan(&n); err != nil || n != 0 {
		t.Errorf("marks left after deleting the account = %d, %v; want 0", n, err)
	}
}
