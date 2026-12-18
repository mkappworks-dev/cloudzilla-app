package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitobj "github.com/go-git/go-git/v5/plumbing/object"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// commitConflictOnMain adds feature.txt to main with other content than the feature branch gave it.
func commitConflictOnMain(t *testing.T, bareDir string) {
	t.Helper()
	work, err := gogit.PlainClone(t.TempDir(), false, &gogit.CloneOptions{URL: bareDir, ReferenceName: plumbing.NewBranchReferenceName("main")})
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Filesystem.Root(), "feature.txt"), []byte("main's own\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("feature.txt"); err != nil {
		t.Fatal(err)
	}
	sig := &gitobj.Signature{Name: "Tester", Email: "t@test.invalid", When: time.Now().UTC()}
	if _, err := wt.Commit("main: feature.txt", &gogit.CommitOptions{Author: sig, Committer: sig}); err != nil {
		t.Fatal(err)
	}
	if err := work.Push(&gogit.PushOptions{RefSpecs: []gitconfig.RefSpec{"refs/heads/main:refs/heads/main"}}); err != nil {
		t.Fatalf("push main: %v", err)
	}
}

func TestPullService_RowMarkers(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	root := t.TempDir()
	branch := "feature-" + suffix
	codeSvc, _ := seedBareRepo(t, root, ownerName, repoName, branch)

	repos := store.NewRepoStore(db)
	pulls := store.NewPullStore(db)
	repoSvc := service.NewRepoService(repos, store.NewUserStore(db), store.NewOrgStore(db), nil, nil, czconfig.GitConfig{})
	svc := service.NewPullService(pulls, repos, repoSvc).WithReviewThreads(store.NewPullReviewThreadStore(db)).
		WithCIDeps(codeSvc, nil, nil, nil, nil, nil)
	ctx := context.Background()
	pr, err := svc.Create(ctx, ownerName, repoName, ownerID, "Markers", "", branch, "main", false, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var threadID int64
	if err := db.QueryRow(`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, started_by_id, started_by_name)
		VALUES ($1, $2, 'feature.txt', 'right', 1, $3, 'u') RETURNING id`, pr.ID, repoID, ownerID).Scan(&threadID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body) VALUES ($1, $2, $3, 'u', $4, 'x')`,
		pr.ID, repoID, ownerID, threadID); err != nil {
		t.Fatal(err)
	}

	rows, _, err := svc.ListWithCIStatus(ctx, ownerName, repoName, store.ListFilter{State: "open", Limit: 50})
	if err != nil || len(rows) != 1 {
		t.Fatalf("list = %v, %v", rows, err)
	}
	if rows[0].HasConflicts || rows[0].UnresolvedThreads != 1 {
		t.Errorf("before the conflict: markers = %+v, want no conflict and 1 unresolved", rows[0].RowMarkers)
	}

	commitConflictOnMain(t, filepath.Join(root, ownerName, repoName+".git"))
	rows, _, err = svc.ListWithCIStatus(ctx, ownerName, repoName, store.ListFilter{State: "open", Limit: 50})
	if err != nil || len(rows) != 1 || !rows[0].HasConflicts {
		t.Errorf("repository list after main took the same file: %+v, %v; want Conflicts", rows, err)
	}

	items, err := pulls.ListForUser(ctx, ownerID, "created", "open")
	if err != nil || len(items) != 1 {
		t.Fatalf("ListForUser = %v, %v", items, err)
	}
	markers, err := svc.ListRowMarkers(ctx, items)
	if err != nil {
		t.Fatal(err)
	}
	if m := markers[pr.ID]; !m.HasConflicts || m.UnresolvedThreads != 1 {
		t.Errorf("/pulls markers = %+v, want Conflicts and 1 unresolved", m)
	}
}
