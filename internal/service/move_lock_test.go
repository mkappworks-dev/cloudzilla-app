package service

import (
	"context"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPushVet_APanicReleasesTheMoveLock(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	cfg := &config.Config{}
	cfg.Git.ReposRoot = t.TempDir()
	cfg.Auth.JWTSecret = "0123456789abcdef0123456789abcdef"
	svcs := New(store.New(db), cfg)
	repo, err := svcs.Repo.Create(ctx, userID, owner, "src", "", false, RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	git, err := svcs.Code.openRepo(ctx, owner, "src")
	if err != nil {
		t.Fatal(err)
	}
	tip, err := git.ResolveRevision("main")
	if err != nil {
		t.Fatal(err)
	}
	view, err := svcs.RefAccess.View(ctx, repo, &userID)
	if err != nil {
		t.Fatal(err)
	}
	free := func(when string) {
		t.Helper()
		lock := svcs.RefAccess.moveLock(repo.ID)
		if !lock.TryLock() {
			t.Fatalf("%s: the lock is held", when)
		}
		lock.Unlock()
	}
	cmd := &packp.Command{Name: "refs/heads/quiet", New: *tip}
	vet := svcs.PushVet.Begin(ctx, repo, git, userID, view)
	vet.private = true

	scan := vet.scan
	vet.scan = nil
	func() {
		defer func() {
			if recover() == nil {
				t.Error("a vet without a scan didn't panic")
			}
		}()
		_ = vet.Check(cmd)
	}()
	free("after a panic in the check")
	if live, err := svcs.RefAccess.lists.LiveBranches(ctx, repo.ID); err != nil || len(live) != 0 {
		t.Errorf("private branches after a check that never ended: %v, %v", live, err)
	}

	vet.scan = scan
	if err := vet.Check(cmd); err != nil {
		t.Fatal(err)
	}
	if svcs.RefAccess.moveLock(repo.ID).TryLock() {
		t.Fatal("an accepted command doesn't hold the lock")
	}
	vet.Abandoned(cmd)
	free("after an abandoned move")
	vet.Abandoned(cmd)
	if live, err := svcs.RefAccess.lists.LiveBranches(ctx, repo.ID); err != nil || live["quiet"] == 0 {
		t.Errorf("a branch that may exist isn't private: %v, %v", live, err)
	}
}
