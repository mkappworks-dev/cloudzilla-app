package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const reserveQuota = 300_000

func quotaMirrorEnv(t *testing.T) mirrorEnv {
	t.Helper()
	e := newMirrorEnvWithQuota(t, testutil.OpenTestDB(t), true, 1, 0, config.QuotaConfig{User: config.QuotaLimits{StorageBytes: reserveQuota}})
	t.Cleanup(e.svc.Quota.Wait)
	return e
}

func noise(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func TestMirrorSync_StopsAtTheStorageQuota(t *testing.T) {
	e := quotaMirrorEnv(t)
	src := testutil.SeedSourceRepo(t)
	m := e.mirror(t, testutil.ServeGitHTTP(t, src.Dir, "", ""), nil)
	if err := e.svc.Mirror.Sync(context.Background(), m); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	e.svc.Quota.Wait()
	before := refs(t, e.git)
	upstream, err := gogit.PlainOpen(src.Dir)
	if err != nil {
		t.Fatal(err)
	}
	st := upstream.Storer
	setRef(t, st, plumbing.NewBranchReferenceName("develop"), writeFileCommit(t, st, writeBlob(t, st, noise(t, reserveQuota)), "big"))

	err = e.svc.Mirror.Sync(context.Background(), m)
	var sync *service.MirrorSyncError
	if !errors.As(err, &sync) || sync.Msg != "The owner's storage quota is used up. The mirror keeps its last copy." {
		t.Errorf("Sync = %v", err)
	}
	if after := refs(t, e.git); after["refs/heads/develop"] != before["refs/heads/develop"] {
		t.Errorf("refs = %v, want %v", after, before)
	}
}

func TestSyncFork_StopsAtTheStorageQuota(t *testing.T) {
	e := quotaMirrorEnv(t)
	ctx := context.Background()
	parentID, _, parent := e.addRepo(t)
	root := writeFileCommit(t, parent.Storer, writeBlob(t, parent.Storer, []byte("a")), "a")
	it, err := parent.Storer.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatal(err)
	}
	if err := it.ForEach(func(o plumbing.EncodedObject) error {
		_, err := e.git.Storer.SetEncodedObject(o)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	setRef(t, e.git.Storer, "refs/heads/main", root)
	big := writeBlob(t, parent.Storer, noise(t, 200_000))
	setRef(t, parent.Storer, "refs/heads/main", writeFileCommit(t, parent.Storer, big, "big", root))
	rs := store.NewRepoStore(e.db)
	fork, err := rs.GetByID(ctx, e.repoID)
	if err != nil {
		t.Fatal(err)
	}
	up, err := rs.GetByID(ctx, parentID)
	if err != nil {
		t.Fatal(err)
	}
	sync := func() error {
		_, err := e.svc.Code.SyncFork(ctx, service.FullView(fork), "main", service.FullView(up), "main", syncAuthor, nil)
		return err
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET size_bytes = 150000 WHERE id = $1`, e.repoID)
	if err := sync(); !errors.Is(err, service.ErrQuotaReached) {
		t.Errorf("with too little space: err = %v", err)
	}
	if e.git.Storer.HasEncodedObject(big) == nil {
		t.Error("the refused sync stored the file")
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET size_bytes = 50000 WHERE id = $1`, e.repoID)
	if err := sync(); err != nil {
		t.Errorf("with enough space: %v", err)
	}
}
