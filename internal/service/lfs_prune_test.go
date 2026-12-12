package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestLFSGCService_Prune(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "owner" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	stores := store.New(db)

	root := t.TempDir()
	name := "testrepo_" + suffix
	gitDir := filepath.Join(root, ownerName, name+".git")
	if err := os.MkdirAll(filepath.Dir(gitDir), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRepo, err := gogit.PlainInit(gitDir, true)
	if err != nil {
		t.Fatal(err)
	}
	oid := func(c string) string { return strings.Repeat(c, 64) }
	kept, onlyDeleted, recent := oid("a"), oid("b"), oid("c")

	base := commitFiles(t, gitRepo.Storer, map[string]string{"a.bin": pushLFSPointer(kept)})
	setRef(t, gitRepo.Storer, "refs/heads/main", base)
	branch := commitFiles(t, gitRepo.Storer, map[string]string{"b.bin": pushLFSPointer(onlyDeleted)}, base)
	setRef(t, gitRepo.Storer, "refs/heads/gone", branch)
	if err := gitRepo.Storer.RemoveReference("refs/heads/gone"); err != nil {
		t.Fatal(err)
	}

	for _, o := range []string{kept, onlyDeleted, recent} {
		if err := stores.LFS.InsertAndLink(ctx, repoID, o, 100); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Exec(t, db, `UPDATE lfs_objects SET created_at = NOW() - INTERVAL '3 days' WHERE repo_id = $1 AND oid <> $2`, repoID, recent)

	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.LFSConfig{Enabled: true, GCGrace: 24 * time.Hour}
	gc := NewLFSGCService(stores.LFS, cfg).WithRepos(stores.Repo, root).WithBackend(backend)
	linked := func() map[string]int64 {
		m, err := stores.LFS.AllLinked(ctx, repoID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	res, err := gc.Prune(ctx, ownerName+"/"+name, true)
	if err != nil || len(res) != 1 || len(res[0].OIDs) != 1 || res[0].OIDs[0] != onlyDeleted {
		t.Fatalf("dry run: %+v, %v", res, err)
	}
	if len(linked()) != 3 {
		t.Fatalf("dry run changed links: %v", linked())
	}

	if _, err := gc.Prune(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	got := linked()
	if _, ok := got[onlyDeleted]; ok || len(got) != 2 {
		t.Fatalf("links after prune = %v", got)
	}
	if n, err := stores.LFS.OwnerBytes(ctx, ownerID, 0); err != nil || n != 200 {
		t.Fatalf("usage = %d, %v; want 200", n, err)
	}

	later := time.Now().Add(48 * time.Hour)
	sweeper := NewLFSGCService(stores.LFS, cfg).WithBackend(backend).WithClock(func() time.Time { return later })
	if err := sweeper.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	sweeper.now = func() time.Time { return later.Add(48 * time.Hour) }
	if err := sweeper.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lfs_blobs WHERE oid = $1`, onlyDeleted).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("unlinked object still stored: rows=%d err=%v", rows, err)
	}
}

func TestLFSGCService_PruneSparesALinkAPushJustVerified(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "owner" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	stores := store.New(db)
	repo, err := stores.Repo.GetByID(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	gitDir := filepath.Join(root, ownerName, repo.Name+".git")
	if err := os.MkdirAll(filepath.Dir(gitDir), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRepo, err := gogit.PlainInit(gitDir, true)
	if err != nil {
		t.Fatal(err)
	}
	setRef(t, gitRepo.Storer, "refs/heads/main", commitFiles(t, gitRepo.Storer, map[string]string{"README": "hi\n"}))

	touched, untouched := strings.Repeat("d", 64), strings.Repeat("e", 64)
	for _, o := range []string{touched, untouched} {
		if err := stores.LFS.InsertAndLink(ctx, repoID, o, 100); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Exec(t, db, `UPDATE lfs_objects SET created_at = NOW() - INTERVAL '3 days' WHERE repo_id = $1`, repoID)

	// The push's commit isn't reachable from any ref yet: the ref update that would make it so comes after the check.
	tip := commitFiles(t, gitRepo.Storer, map[string]string{"big.bin": pushLFSPointer(touched)})
	if err := newLFSPushCheck(stores.LFS, repo, gitRepo.Storer, 0).check(ctx, tip); err != nil {
		t.Fatal(err)
	}

	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gc := NewLFSGCService(stores.LFS, config.LFSConfig{Enabled: true, GCGrace: 24 * time.Hour}).WithRepos(stores.Repo, root).WithBackend(backend)
	if _, err := gc.Prune(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	got, err := stores.LFS.AllLinked(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[touched]; !ok || len(got) != 1 {
		t.Errorf("links after prune = %v; want only the one the push verified", got)
	}
}

func TestLFSStore_UnlinkSkipsALinkTouchedSinceTheCutoffWasRead(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "owner"+suffix, suffix)
	lfs := store.New(db).LFS
	oid := strings.Repeat("f", 64)
	if err := lfs.InsertAndLink(ctx, repoID, oid, 10); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `UPDATE lfs_objects SET created_at = NOW() - INTERVAL '3 days' WHERE repo_id = $1`, repoID)
	cutoff := time.Now().Add(-24 * time.Hour)

	old, err := lfs.LinkedBefore(ctx, repoID, cutoff)
	if err != nil || len(old) != 1 {
		t.Fatalf("old links = %v, %v", old, err)
	}
	if _, err := lfs.TouchLinked(ctx, repoID, old); err != nil {
		t.Fatal(err)
	}
	if err := lfs.Unlink(ctx, repoID, old, cutoff); err != nil {
		t.Fatal(err)
	}
	if got, _ := lfs.AllLinked(ctx, repoID); len(got) != 1 {
		t.Errorf("a touched link was unlinked: %v", got)
	}
	if later, _ := lfs.LinkedBefore(ctx, repoID, cutoff); len(later) != 0 {
		t.Errorf("a touched link still listed as old: %v", later)
	}
}
