package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitobj "github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func seedReleaseRepo(t *testing.T, owner, name string, tags ...string) string {
	t.Helper()
	root := t.TempDir()

	bareDir := filepath.Join(root, owner, name+".git")
	if err := os.MkdirAll(filepath.Dir(bareDir), 0o755); err != nil {
		t.Fatalf("mkdir owner: %v", err)
	}
	testutil.InitBareRepo(t, bareDir)

	workDir := t.TempDir()
	work, err := gogit.PlainInit(workDir, false)
	if err != nil {
		t.Fatalf("plain init work: %v", err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "f.txt"), []byte("seed"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := wt.Add("f.txt"); err != nil {
		t.Fatalf("add: %v", err)
	}
	sig := &gitobj.Signature{Name: "Tester", Email: "tester@test.invalid", When: time.Now().UTC()}
	commit, err := wt.Commit("seed commit", &gogit.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	for _, tag := range tags {
		if _, err := work.CreateTag(tag, commit, nil); err != nil {
			t.Fatalf("create tag %s: %v", tag, err)
		}
	}

	if _, err := work.CreateRemote(&gitconfig.RemoteConfig{
		Name: "bare",
		URLs: []string{bareDir},
	}); err != nil {
		t.Fatalf("create remote: %v", err)
	}
	head, err := work.Head()
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	refSpecs := []gitconfig.RefSpec{gitconfig.RefSpec(head.Name().String() + ":refs/heads/main")}
	if len(tags) > 0 {
		refSpecs = append(refSpecs, "refs/tags/*:refs/tags/*")
	}
	if err := work.Push(&gogit.PushOptions{RemoteName: "bare", RefSpecs: refSpecs}); err != nil {
		t.Fatalf("push: %v", err)
	}
	return root
}

func newReleaseSvc(t *testing.T, tags ...string) (*service.ReleaseService, string, string, int64) {
	t.Helper()
	svc, _, owner, repo, authorID := newReleaseSvcWithCode(t, tags...)
	return svc, owner, repo, authorID
}

func newReleaseSvcWithCode(t *testing.T, tags ...string) (*service.ReleaseService, *service.CodeService, string, string, int64) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	code := service.NewCodeService(config.GitConfig{ReposRoot: seedReleaseRepo(t, ownerName, repoName, tags...)})
	return service.NewReleaseService(store.NewReleaseStore(db), store.NewRepoStore(db), code), code, ownerName, repoName, ownerID
}

func TestReleaseService_Delete_RemovesRelease(t *testing.T) {
	svc, owner, repo, authorID := newReleaseSvc(t, "v4.0.0")

	r, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, "v4.0.0", "main", "Release 4.0", "", false, false, authorID)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := svc.Delete(context.Background(), owner, repo, r.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err = svc.GetByTag(context.Background(), owner, repo, "v4.0.0")
	if err == nil {
		t.Error("GetByTag must return an error after the release is deleted")
	}
}

func TestReleaseService_Create_CreatesTagOnTargetBranch(t *testing.T) {
	svc, code, owner, repo, authorID := newReleaseSvcWithCode(t)
	ctx, view := context.Background(), service.FullViewOf(owner, repo)

	r, err := svc.Create(ctx, view, owner, repo, "v5.0.0", "main", "Release 5.0", "", false, false, authorID)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if found, err := svc.GetByTag(ctx, owner, repo, "v5.0.0"); err != nil || found.ID != r.ID {
		t.Errorf("GetByTag = %+v, %v; want release %d", found, err, r.ID)
	}
	tip := code.RefHash(ctx, view, plumbing.NewBranchReferenceName("main"))
	if tag := code.RefHash(ctx, view, plumbing.NewTagReferenceName("v5.0.0")); tag == "" || tag != tip {
		t.Errorf("the tag is at %q, want main's %q", tag, tip)
	}
}

func TestReleaseService_Create_FailsWhenTargetBranchMissing(t *testing.T) {
	svc, owner, repo, authorID := newReleaseSvc(t)

	_, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, "v6.0.0", "no-such-branch", "Release 6.0", "", false, false, authorID)
	if err == nil {
		t.Error("Create must fail when the target branch does not exist")
	}
}

func TestReleaseService_Create_DuplicateTagReturnsSentinel(t *testing.T) {
	svc, owner, repo, authorID := newReleaseSvc(t, "v7.0.0")

	if _, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, "v7.0.0", "main", "Release 7.0", "", false, false, authorID); err != nil {
		t.Fatalf("first Create: %v", err)
	}

	_, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, "v7.0.0", "main", "Release 7.0 again", "", false, false, authorID)
	if !errors.Is(err, service.ErrReleaseTagInUse) {
		t.Errorf("want ErrReleaseTagInUse, got %v", err)
	}
}

func TestReleaseService_Create_RejectsInvalidTagName(t *testing.T) {
	svc, owner, repo, authorID := newReleaseSvc(t)

	cases := []string{
		"../etc/passwd",
		"/abs",
		"trailing/",
		"double//slash",
		".hidden",
		"has spaces",
		"semicolon;injected",
		"unicode-✨-tag",
		"",
	}
	for _, tag := range cases {
		_, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, tag, "main", "x", "", false, false, authorID)
		if !errors.Is(err, service.ErrInvalidTagName) {
			t.Errorf("Create(tag=%q): want ErrInvalidTagName, got %v", tag, err)
		}
	}
}

func TestReleaseService_Update_RejectsInvalidTagName(t *testing.T) {
	svc, owner, repo, authorID := newReleaseSvc(t, "v8.0.0")

	r, err := svc.Create(context.Background(), service.FullViewOf(owner, repo), owner, repo, "v8.0.0", "main", "Release 8.0", "", false, false, authorID)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	_, err = svc.Update(context.Background(), owner, repo, r.ID, "../etc/passwd", "x", "", false, false)
	if !errors.Is(err, service.ErrInvalidTagName) {
		t.Errorf("Update(tag=../etc/passwd): want ErrInvalidTagName, got %v", err)
	}
}
