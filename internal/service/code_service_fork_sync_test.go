package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

var syncAuthor = service.GitAuthor{Name: "Syncer", Email: "syncer@example.test"}

func (e *forkPullEnv) commitOn(t *testing.T, owner, repo, path, content string) {
	t.Helper()
	if _, err := e.code.CommitFile(context.Background(), service.FullViewOf(owner, repo), "main", path, []byte(content), syncAuthor, "change "+path); err != nil {
		t.Fatalf("commit %s on %s/%s: %v", path, owner, repo, err)
	}
}

func (e *forkPullEnv) forkMain(t *testing.T) plumbing.Hash {
	t.Helper()
	g, err := gogit.PlainOpen(filepath.Join(e.root, e.forkOwner, e.forkRepo+".git"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := g.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		t.Fatal(err)
	}
	return ref.Hash()
}

func (e *forkPullEnv) sync(t *testing.T) (service.RefUpdate, error) {
	t.Helper()
	return e.code.SyncFork(context.Background(), service.FullViewOf(e.forkOwner, e.forkRepo), "main", service.FullViewOf(e.upOwner, e.upRepo), "main", syncAuthor, nil)
}

func TestForkDivergence_CountsEachSide(t *testing.T) {
	e := newForkPullEnv(t)
	e.commitOn(t, e.forkOwner, e.forkRepo, "fork.txt", "f\n")
	e.commitOn(t, e.upOwner, e.upRepo, "up1.txt", "1\n")
	e.commitOn(t, e.upOwner, e.upRepo, "up2.txt", "2\n")

	got, err := e.code.ForkDivergence(context.Background(), service.FullViewOf(e.forkOwner, e.forkRepo), "main", service.FullViewOf(e.upOwner, e.upRepo), "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Ahead != 1 || got.Behind != 2 {
		t.Fatalf("got ahead %d behind %d, want 1 and 2", got.Ahead, got.Behind)
	}
}

func TestSyncFork_FastForwardsAFork_WithNoCommitsOfItsOwn(t *testing.T) {
	e := newForkPullEnv(t)
	e.commitOn(t, e.upOwner, e.upRepo, "up.txt", "u\n")
	upTip, _, err := e.code.ResolveRef(context.Background(), service.FullViewOf(e.upOwner, e.upRepo), "main")
	if err != nil {
		t.Fatal(err)
	}
	old := e.forkMain(t)

	upd, err := e.sync(t)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if upd.Branch != "main" || upd.Old != old || upd.New != upTip.Hash || e.forkMain(t) != upTip.Hash {
		t.Fatalf("update %+v, fork main %s, want a fast-forward from %s to %s", upd, e.forkMain(t), old, upTip.Hash)
	}
	if _, err := e.sync(t); !errors.Is(err, service.ErrForkUpToDate) {
		t.Fatalf("second sync: got %v, want ErrForkUpToDate", err)
	}
}

func TestSyncFork_MergesWhenBothSidesMoved(t *testing.T) {
	e := newForkPullEnv(t)
	e.commitOn(t, e.forkOwner, e.forkRepo, "fork.txt", "f\n")
	e.commitOn(t, e.upOwner, e.upRepo, "up.txt", "u\n")
	forkTip, upTip := e.forkMain(t), mustTip(t, e, "main")

	upd, err := e.sync(t)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	merge, _, err := e.code.ResolveRef(context.Background(), service.FullViewOf(e.forkOwner, e.forkRepo), "main")
	if err != nil {
		t.Fatal(err)
	}
	if merge.Hash != upd.New || len(merge.ParentHashes) != 2 || merge.ParentHashes[0] != forkTip || merge.ParentHashes[1] != upTip {
		t.Fatalf("fork main %s parents %v, want a merge of %s and %s", merge.Hash, merge.ParentHashes, forkTip, upTip)
	}
	for _, path := range []string{"fork.txt", "up.txt"} {
		if _, err := merge.File(path); err != nil {
			t.Errorf("merged tree lacks %s: %v", path, err)
		}
	}
	got, err := e.code.ForkDivergence(context.Background(), service.FullViewOf(e.forkOwner, e.forkRepo), "main", service.FullViewOf(e.upOwner, e.upRepo), "main")
	if err != nil || got.Behind != 0 || got.Ahead != 2 {
		t.Fatalf("after sync: %+v, %v; want behind 0 and ahead 2 (own commit and the merge)", got, err)
	}
}

func TestSyncFork_ConflictChangesNothing(t *testing.T) {
	e := newForkPullEnv(t)
	e.commitOn(t, e.forkOwner, e.forkRepo, "same.txt", "fork\n")
	e.commitOn(t, e.upOwner, e.upRepo, "same.txt", "parent\n")
	before := e.forkMain(t)

	if _, err := e.sync(t); !errors.Is(err, service.ErrForkSyncConflict) {
		t.Fatalf("got %v, want ErrForkSyncConflict", err)
	}
	if e.forkMain(t) != before {
		t.Fatal("a refused sync moved the fork's branch")
	}
	forkGit, err := gogit.PlainOpen(filepath.Join(e.root, e.forkOwner, e.forkRepo+".git"))
	if err != nil {
		t.Fatal(err)
	}
	if upTip := mustTip(t, e, "main"); forkGit.Storer.HasEncodedObject(upTip) == nil {
		t.Fatal("a refused sync copied the parent's commits into the fork")
	}
}

func TestSyncFork_NotBehindIsANoOp(t *testing.T) {
	e := newForkPullEnv(t)
	e.commitOn(t, e.forkOwner, e.forkRepo, "fork.txt", "f\n")
	before := e.forkMain(t)

	if _, err := e.sync(t); !errors.Is(err, service.ErrForkUpToDate) {
		t.Fatalf("got %v, want ErrForkUpToDate", err)
	}
	if e.forkMain(t) != before {
		t.Fatal("a no-op sync moved the fork's branch")
	}
}

func mustTip(t *testing.T, e *forkPullEnv, branch string) plumbing.Hash {
	t.Helper()
	c, _, err := e.code.ResolveRef(context.Background(), service.FullViewOf(e.upOwner, e.upRepo), branch)
	if err != nil {
		t.Fatal(err)
	}
	return c.Hash
}
