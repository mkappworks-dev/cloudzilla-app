package service_test

import (
	"context"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPushMirrorSync_LeavesPrivateBranchesOut(t *testing.T) {
	e := newMirrorEnv(t, true)
	ctx := context.Background()
	first, second := e.seedPushHistory(t)
	secret := testutil.WriteCommit(t, e.git.Storer, "secret", second)
	lists := store.NewInviteListStore(e.db)
	l, err := lists.Create(ctx, e.repoID, e.ownerID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"never-mirrored", "mirrored-before", "gone"} {
		if err := lists.AddBranch(ctx, e.repoID, name, l.ID, &e.ownerID); err != nil {
			t.Fatal(err)
		}
		if name != "gone" {
			setRef(t, e.git.Storer, plumbing.NewBranchReferenceName(name), secret)
		}
	}
	if err := lists.BranchDeleted(ctx, e.repoID, "gone"); err != nil {
		t.Fatal(err)
	}

	remote := newPushRemote(t, "", "")
	copied := testutil.WriteCommit(t, remote.git.Storer, "copied")
	for _, name := range []string{"mirrored-before", "gone", "stray"} {
		setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName(name), copied)
	}
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url})
	if note, err := e.svc.PushMirror.Sync(ctx, m); err != nil || note != "" {
		t.Fatalf("Sync = %q, %v", note, err)
	}
	want := map[string]string{
		branchRef("main"): second.String(), branchRef("develop"): first.String(), "refs/tags/v1": first.String(),
		branchRef("mirrored-before"): copied.String(), branchRef("gone"): copied.String(),
	}
	got := refs(t, remote.git)
	delete(got, "HEAD")
	if !mapsEqual(got, want) {
		t.Errorf("remote refs = %v, want %v", got, want)
	}
	if remote.git.Storer.HasEncodedObject(secret) == nil {
		t.Error("the remote holds the private commit")
	}
}
