package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	overTheLimit    = "The repository holds a file larger than this instance's limit of 64 KiB for one file. An administrator can raise git.max_object_bytes."
	testObjectLimit = 64 << 10
)

func TestMirrorSync_AFileOverTheObjectLimitKeepsTheLastCopy(t *testing.T) {
	e := newMirrorEnvLimited(t, testutil.OpenTestDB(t), true, 1, testObjectLimit)
	src := testutil.SeedSourceRepo(t)
	m := e.mirror(t, testutil.ServeGitHTTP(t, src.Dir, "", ""), nil)
	if err := e.svc.Mirror.Sync(context.Background(), m); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	before := refs(t, e.git)
	upstream, err := gogit.PlainOpen(src.Dir)
	if err != nil {
		t.Fatal(err)
	}
	st := upstream.Storer
	setRef(t, st, plumbing.NewBranchReferenceName("develop"), writeFileCommit(t, st, writeBlob(t, st, []byte(strings.Repeat("0", testObjectLimit+1))), "big"))

	err = e.svc.Mirror.Sync(context.Background(), m)
	var sync *service.MirrorSyncError
	if !errors.As(err, &sync) || sync.Msg != overTheLimit {
		t.Errorf("Sync = %v, want %q", err, overTheLimit)
	}
	after := refs(t, e.git)
	if len(after) != len(before) || after["refs/heads/develop"] != before["refs/heads/develop"] {
		t.Errorf("refs = %v, want %v", after, before)
	}
}

func TestActionFetch_AFileOverTheObjectLimit(t *testing.T) {
	o := newOutsideEnv(t, nil)
	o.svcs.ActionSource.WithMaxObjectBytes(testObjectLimit)
	sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction, "blob": strings.Repeat("0", testObjectLimit+1)})
	wantErr(t, "a file over the limit", o.fetch(sha), "holds a file larger than this server's limit of 64 KiB for one file")
}
