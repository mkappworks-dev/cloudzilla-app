package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const pushLFSOID = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"

func pushLFSPointer(oid string) string {
	return "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize 12\n"
}

func TestLFSPushCheck(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, owner, "owner"+suffix, suffix)
	stores := store.New(db)
	repo, err := stores.Repo.GetByID(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}

	st := memory.NewStorage()
	base := commitFiles(t, st, map[string]string{"README": "hi\n"})
	setRef(t, st, "refs/heads/main", base)

	check := func(files map[string]string) error {
		tip := commitFiles(t, st, files, base)
		return newLFSPushCheck(stores.LFS, repo, st, 0).check(ctx, tip)
	}

	t.Run("missing object is refused with path and oid", func(t *testing.T) {
		err := check(map[string]string{"assets/big.bin": pushLFSPointer(pushLFSOID)})
		var miss *MissingLFSObjectError
		if !errors.As(err, &miss) || miss.Path != "assets/big.bin" || miss.OID != pushLFSOID {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(err.Error(), "assets/big.bin") || !strings.Contains(err.Error(), pushLFSOID) {
			t.Errorf("message omits path or oid: %v", err)
		}
	})

	t.Run("non-pointer small blob is ignored", func(t *testing.T) {
		if err := check(map[string]string{"notes.txt": "version 2\n"}); err != nil {
			t.Fatal(err)
		}
	})

	if err := stores.LFS.InsertAndLink(ctx, repoID, pushLFSOID, 12); err != nil {
		t.Fatal(err)
	}
	t.Run("accepted once the object is linked", func(t *testing.T) {
		if err := check(map[string]string{"assets/big.bin": pushLFSPointer(pushLFSOID)}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPushVet_LFSVerification(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, owner, "owner"+suffix, suffix)
	stores := store.New(db)
	repo, err := stores.Repo.GetByID(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}
	gitRepo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	st := gitRepo.Storer
	base := commitFiles(t, st, map[string]string{"README": "hi\n"})
	setRef(t, st, "refs/heads/main", base)
	tip := commitFiles(t, st, map[string]string{"big.bin": pushLFSPointer(pushLFSOID)}, base)

	begin := func(cfg config.LFSConfig) *PushVet {
		svc := NewPushVetService(nil, nil).WithLFS(stores.LFS, cfg)
		return svc.Begin(ctx, repo, gitRepo, 0, RefView{})
	}
	update := &packp.Command{Name: "refs/heads/feature", Old: plumbing.ZeroHash, New: tip}

	if err := begin(config.LFSConfig{Enabled: true, VerifyPointersOnPush: true}).checkLFS(update); err == nil {
		t.Error("an update naming a missing object was accepted")
	}
	del := &packp.Command{Name: "refs/heads/main", Old: base, New: plumbing.ZeroHash}
	if err := begin(config.LFSConfig{Enabled: true, VerifyPointersOnPush: true}).checkLFS(del); err != nil {
		t.Errorf("delete: %v", err)
	}
	for name, cfg := range map[string]config.LFSConfig{
		"LFS disabled":     {Enabled: false, VerifyPointersOnPush: true},
		"verification off": {Enabled: true, VerifyPointersOnPush: false},
	} {
		if err := begin(cfg).checkLFS(update); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPushVet_LFSBlobCapIsConfigurable(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, owner, "owner"+suffix, suffix)
	stores := store.New(db)
	repo, err := stores.Repo.GetByID(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}
	gitRepo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	base := commitFiles(t, gitRepo.Storer, map[string]string{"README": "hi\n"})
	setRef(t, gitRepo.Storer, "refs/heads/main", base)
	// The tree is walked in name order, so a.txt is read before the pointer.
	tip := commitFiles(t, gitRepo.Storer, map[string]string{"a.txt": "a\n", "big.bin": pushLFSPointer(pushLFSOID)}, base)
	update := &packp.Command{Name: "refs/heads/feature", Old: plumbing.ZeroHash, New: tip}

	for _, tc := range []struct {
		max     int
		refused bool
	}{{1, false}, {2, true}, {0, true}} {
		cfg := config.LFSConfig{Enabled: true, VerifyPointersOnPush: true, PushCheckMaxBlobs: tc.max}
		err := NewPushVetService(nil, nil).WithLFS(stores.LFS, cfg).Begin(ctx, repo, gitRepo, 0, RefView{}).checkLFS(update)
		if (err != nil) != tc.refused {
			t.Errorf("push_check_max_blobs %d: err = %v, want refused %v", tc.max, err, tc.refused)
		}
	}
}
