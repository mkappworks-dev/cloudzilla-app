package service_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// pushRemote is a bare repo served over smart HTTP that accepts pushes.
type pushRemote struct {
	git *gogit.Repository
	url string
}

func newPushRemote(t *testing.T, user, pass string) pushRemote {
	t.Helper()
	dir := t.TempDir()
	git, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatalf("init remote: %v", err)
	}
	return pushRemote{git: git, url: testutil.ServeGitHTTP(t, dir, user, pass)}
}

// seedPushHistory gives the local repo main (second), develop (first) and tag v1 (first).
func (e mirrorEnv) seedPushHistory(t *testing.T) (first, second plumbing.Hash) {
	t.Helper()
	first = testutil.WriteCommit(t, e.git.Storer, "first")
	second = testutil.WriteCommit(t, e.git.Storer, "second", first)
	setRef(t, e.git.Storer, plumbing.NewBranchReferenceName("main"), second)
	setRef(t, e.git.Storer, plumbing.NewBranchReferenceName("develop"), first)
	setRef(t, e.git.Storer, plumbing.NewTagReferenceName("v1"), first)
	return first, second
}

func (e mirrorEnv) pushMirror(t *testing.T, in service.PushMirrorInput) *model.PushMirror {
	t.Helper()
	if in.RemoteURL == "" {
		t.Fatal("pushMirror needs a remote URL")
	}
	m, err := e.svc.PushMirror.Create(context.Background(), e.repoID, e.ownerID, in)
	if err != nil {
		t.Fatalf("create push mirror: %v", err)
	}
	return m
}

func (e mirrorEnv) getPushMirror(t *testing.T, id int64) *model.PushMirror {
	t.Helper()
	m, err := e.svc.PushMirror.Get(context.Background(), e.repoID, id)
	if err != nil {
		t.Fatalf("get push mirror: %v", err)
	}
	return m
}

func branchRef(name string) string { return "refs/heads/" + name }

func TestPushMirrorSync_OverwritePushesBranchesAndTagsAndPrunes(t *testing.T) {
	e := newMirrorEnv(t, true)
	first, second := e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	stray := testutil.WriteCommit(t, remote.git.Storer, "stray")
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("main"), stray)
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("old"), stray)
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url})

	note, err := e.svc.PushMirror.Sync(context.Background(), m)
	if err != nil || note != "" {
		t.Fatalf("Sync = %q, %v", note, err)
	}

	want := map[string]string{
		branchRef("main"):    second.String(),
		branchRef("develop"): first.String(),
		"refs/tags/v1":       first.String(),
	}
	got := refs(t, remote.git)
	delete(got, "HEAD")
	if !mapsEqual(got, want) {
		t.Errorf("remote refs = %v, want %v", got, want)
	}
}

func TestPushMirrorSync_UpToDateIsSuccess(t *testing.T) {
	e := newMirrorEnv(t, true)
	_, second := e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url})
	ctx := context.Background()

	for i := range 2 {
		if note, err := e.svc.PushMirror.Sync(ctx, m); err != nil || note != "" {
			t.Fatalf("Sync #%d = %q, %v", i+1, note, err)
		}
		if got := refs(t, remote.git)[branchRef("main")]; got != second.String() {
			t.Fatalf("after Sync #%d remote main = %q, want %s", i+1, got, second)
		}
	}
}

func TestPushMirrorSync_EmptyRepoLeavesTheRemoteAlone(t *testing.T) {
	e := newMirrorEnv(t, true)
	remote := newPushRemote(t, "", "")
	kept := testutil.WriteCommit(t, remote.git.Storer, "kept")
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("main"), kept)
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url})

	if note, err := e.svc.PushMirror.Sync(context.Background(), m); err != nil || note != "" {
		t.Fatalf("Sync = %q, %v", note, err)
	}
	if got := refs(t, remote.git)[branchRef("main")]; got != kept.String() {
		t.Errorf("remote main = %q, want it kept at %s", got, kept)
	}
}

func TestPushMirrorSync_KeepDivergentLeavesThemAlone(t *testing.T) {
	e := newMirrorEnv(t, true)
	first, second := e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	foreign := testutil.WriteCommit(t, remote.git.Storer, "foreign")
	remoteFirst := testutil.WriteCommit(t, remote.git.Storer, "first")
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("main"), foreign)
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("develop"), remoteFirst)
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("theirs"), foreign)
	setRef(t, remote.git.Storer, plumbing.NewTagReferenceName("v1"), foreign)
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, KeepDivergentRefs: true})
	// Their copy of "first" is the same commit, so develop fast-forwards from it.
	if remoteFirst != first {
		t.Fatalf("remote first %s != local first %s", remoteFirst, first)
	}
	setRef(t, e.git.Storer, plumbing.NewBranchReferenceName("develop"), second)

	note, err := e.svc.PushMirror.Sync(context.Background(), m)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if want := "2 refs diverged: main, v1"; note != want {
		t.Errorf("note = %q, want %q", note, want)
	}
	got := refs(t, remote.git)
	if got[branchRef("main")] != foreign.String() || got["refs/tags/v1"] != foreign.String() {
		t.Errorf("a divergent ref was overwritten: %v", got)
	}
	if got[branchRef("develop")] != second.String() {
		t.Errorf("develop = %s, want it fast-forwarded to %s", got[branchRef("develop")], second)
	}
	if got[branchRef("theirs")] != foreign.String() {
		t.Errorf("a remote-only branch was pruned: %v", got)
	}
}

func TestPushMirrorSync_KeepDivergentPushesToAnEmptyRemote(t *testing.T) {
	e := newMirrorEnv(t, true)
	first, second := e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, KeepDivergentRefs: true})

	if note, err := e.svc.PushMirror.Sync(context.Background(), m); err != nil || note != "" {
		t.Fatalf("Sync = %q, %v", note, err)
	}

	got := refs(t, remote.git)
	if got[branchRef("main")] != second.String() || got[branchRef("develop")] != first.String() || got["refs/tags/v1"] != first.String() {
		t.Errorf("remote refs = %v", got)
	}
}

func TestPushMirrorRun_RecordsDivergedAsSuccess(t *testing.T) {
	e := newMirrorEnvOn(t, testutil.OpenFreshTestDB(t), true, 1)
	e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	setRef(t, remote.git.Storer, plumbing.NewBranchReferenceName("main"), testutil.WriteCommit(t, remote.git.Storer, "foreign"))
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, KeepDivergentRefs: true})
	e.runPushLoop(t)

	waitFor(t, "the sync to be recorded", func() bool { return e.getPushMirror(t, m.ID).LastSuccessAt != nil })

	got := e.getPushMirror(t, m.ID)
	if got.ConsecutiveFailures != 0 || got.LastError != "1 ref diverged: main" || got.LeaseUntil != nil {
		t.Errorf("after a diverged sync: failures %d, error %q, lease %v", got.ConsecutiveFailures, got.LastError, got.LeaseUntil)
	}
}

func TestPushMirrorRun_BadCredentialsBackOff(t *testing.T) {
	e := newMirrorEnvOn(t, testutil.OpenFreshTestDB(t), true, 1)
	e.seedPushHistory(t)
	remote := newPushRemote(t, "alice", "right")
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, AuthUsername: "alice", AuthToken: "wrong"})
	e.runPushLoop(t)

	waitFor(t, "the failure to be recorded", func() bool { return e.getPushMirror(t, m.ID).ConsecutiveFailures == 1 })

	got := e.getPushMirror(t, m.ID)
	if !strings.Contains(got.LastError, "credentials were rejected") || strings.Contains(got.LastError, "wrong") {
		t.Errorf("last_error = %q", got.LastError)
	}
	if got.LastSuccessAt != nil || got.LeaseUntil != nil {
		t.Errorf("after a failed sync: %+v", got)
	}
	if gap := got.NextSyncAt.Sub(*got.LastSyncAt); gap < time.Hour-time.Minute {
		t.Errorf("next sync %v after the failure, want a backoff of at least the interval", gap)
	}
}

func TestPushMirrorSync_SendsStoredCredentials(t *testing.T) {
	e := newMirrorEnv(t, true)
	first, _ := e.seedPushHistory(t)
	remote := newPushRemote(t, "alice", "s3cret")
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, AuthUsername: "alice", AuthToken: "s3cret"})
	if m.AuthTokenEnc == nil || strings.Contains(string(m.AuthTokenEnc), "s3cret") {
		t.Fatalf("stored token = %q, want it sealed", m.AuthTokenEnc)
	}

	if note, err := e.svc.PushMirror.Sync(context.Background(), m); err != nil || note != "" {
		t.Fatalf("Sync = %q, %v", note, err)
	}
	if got := refs(t, remote.git)["refs/tags/v1"]; got != first.String() {
		t.Errorf("remote v1 = %q, want %s", got, first)
	}
}

func TestPushMirrorOnRefsChanged_OnlySyncOnPushMirrorsBecomeDue(t *testing.T) {
	e := newMirrorEnv(t, true)
	ctx := context.Background()
	remote := newPushRemote(t, "", "")
	eager := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, SyncOnPush: true})
	lazy := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url})
	pushOff := func(id int64) {
		t.Helper()
		if _, err := e.db.ExecContext(ctx, `UPDATE push_mirrors SET next_sync_at = NOW() + INTERVAL '1 day' WHERE id = $1`, id); err != nil {
			t.Fatalf("defer mirror: %v", err)
		}
	}
	pushOff(eager.ID)
	pushOff(lazy.ID)

	e.svc.PushMirror.OnRefsChanged(ctx, e.repoID)

	if got := e.getPushMirror(t, eager.ID); got.NextSyncAt.After(time.Now().Add(time.Minute)) {
		t.Errorf("sync_on_push mirror next sync = %v, want now", got.NextSyncAt)
	}
	if got := e.getPushMirror(t, lazy.ID); got.NextSyncAt.Before(time.Now().Add(time.Hour)) {
		t.Errorf("timer-only mirror next sync = %v, want it left alone", got.NextSyncAt)
	}
}

func TestPushMirrorRun_PushToTheRepoSyncsIt(t *testing.T) {
	e := newMirrorEnvOn(t, testutil.OpenFreshTestDB(t), true, 1)
	first, _ := e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: remote.url, SyncOnPush: true})
	e.runPushLoop(t)
	waitFor(t, "the first sync", func() bool { return e.getPushMirror(t, m.ID).LastSuccessAt != nil })

	next := testutil.WriteCommit(t, e.git.Storer, "next", first)
	setRef(t, e.git.Storer, plumbing.NewBranchReferenceName("develop"), next)
	e.svc.PushMirror.OnRefsChanged(context.Background(), e.repoID)

	// An hour-long interval and a 30s poll: only the wake-up on push explains it.
	waitFor(t, "the push to be mirrored", func() bool { return refs(t, remote.git)[branchRef("develop")] == next.String() })
}

func TestPushMirrorCreate_RefusesPrivateURLUnlessAllowed(t *testing.T) {
	ctx := context.Background()
	strict := newMirrorEnv(t, false)
	_, err := strict.svc.PushMirror.Create(ctx, strict.repoID, strict.ownerID, service.PushMirrorInput{RemoteURL: "https://127.0.0.1/backup.git"})
	var urlErr *service.PushMirrorURLError
	if !errors.As(err, &urlErr) || !strings.Contains(err.Error(), "mirror.allow_local_networks") {
		t.Fatalf("Create = %v, want a private-network refusal", err)
	}
	if got, _ := strict.svc.PushMirror.List(ctx, strict.repoID); len(got) != 0 {
		t.Errorf("a refused mirror was saved: %v", got)
	}
	if _, err := strict.svc.PushMirror.Create(ctx, strict.repoID, strict.ownerID, service.PushMirrorInput{RemoteURL: "git@example.com:a/b.git"}); !errors.Is(err, service.ErrImportURL) {
		t.Errorf("Create with an SSH remote = %v, want ErrImportURL", err)
	}

	lax := newMirrorEnv(t, true)
	if _, err := lax.svc.PushMirror.Create(ctx, lax.repoID, lax.ownerID, service.PushMirrorInput{RemoteURL: "https://127.0.0.1/backup.git"}); err != nil {
		t.Errorf("Create with allow_local_networks = %v", err)
	}
}

func TestPushMirrorSync_RefusesPrivateRemoteAtDialTime(t *testing.T) {
	e := newMirrorEnv(t, false)
	e.seedPushHistory(t)
	remote := newPushRemote(t, "", "")
	m := &model.PushMirror{RepoID: e.repoID, RemoteURL: remote.url, Interval: time.Hour, SyncOnPush: true}
	// Saved straight to the store: Create would refuse the URL, and a DNS answer can change after it did.
	if err := store.NewPushMirrorStore(e.db).Create(context.Background(), m, 10); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, err := e.svc.PushMirror.Sync(context.Background(), m)

	var syncErr *service.MirrorSyncError
	if !errors.As(err, &syncErr) || !strings.Contains(syncErr.Msg, "private network") {
		t.Fatalf("Sync = %v, want a private-network refusal", err)
	}
}

func TestPushMirrorCreate_CapsAtTenPerRepo(t *testing.T) {
	e := newMirrorEnv(t, true)
	ctx := context.Background()
	for i := range service.MaxPushMirrorsPerRepo {
		e.pushMirror(t, service.PushMirrorInput{RemoteURL: "https://example.com/" + string(rune('a'+i)) + ".git"})
	}

	_, err := e.svc.PushMirror.Create(ctx, e.repoID, e.ownerID, service.PushMirrorInput{RemoteURL: "https://example.com/extra.git"})

	if !errors.Is(err, service.ErrPushMirrorLimit) {
		t.Fatalf("Create past the cap = %v, want ErrPushMirrorLimit", err)
	}
	other, _, _ := e.addRepo(t)
	if _, err := e.svc.PushMirror.Create(ctx, other, e.ownerID, service.PushMirrorInput{RemoteURL: "https://example.com/extra.git"}); err != nil {
		t.Errorf("another repo's first mirror = %v", err)
	}
}

func TestPushMirrorUpdate_KeepsTokenAndReschedules(t *testing.T) {
	e := newMirrorEnv(t, true)
	ctx := context.Background()
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: "https://example.com/a.git", AuthUsername: "bot", AuthToken: "tok", Interval: time.Hour})
	sealed := m.AuthTokenEnc
	empty := ""

	got, changed, err := e.svc.PushMirror.Update(ctx, e.repoID, m.ID, service.PushMirrorUpdate{AuthToken: &empty})
	if err != nil || len(changed) != 0 || string(got.AuthTokenEnc) != string(sealed) {
		t.Fatalf("empty token update = %v changed %v token kept %v", err, changed, string(got.AuthTokenEnc) == string(sealed))
	}
	yes := true
	got, changed, err = e.svc.PushMirror.Update(ctx, e.repoID, m.ID, service.PushMirrorUpdate{KeepDivergentRefs: &yes})
	if err != nil || len(changed) != 1 || !got.KeepDivergentRefs {
		t.Fatalf("keep_divergent_refs update = %v changed %v", err, changed)
	}
	if _, _, err := e.svc.PushMirror.Update(ctx, e.repoID, m.ID+1000, service.PushMirrorUpdate{}); !errors.Is(err, service.ErrPushMirrorNotFound) {
		t.Errorf("update of a missing mirror = %v", err)
	}
	if err := e.svc.PushMirror.Delete(ctx, e.repoID, m.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := e.svc.PushMirror.Delete(ctx, e.repoID, m.ID); !errors.Is(err, service.ErrPushMirrorNotFound) {
		t.Errorf("second Delete = %v", err)
	}
}

func TestPushMirrorCascade_RepoDeleteRemovesRows(t *testing.T) {
	e := newMirrorEnv(t, true)
	e.pushMirror(t, service.PushMirrorInput{RemoteURL: "https://example.com/a.git"})
	if _, err := e.db.Exec(`DELETE FROM repositories WHERE id = $1`, e.repoID); err != nil {
		t.Fatalf("delete repo: %v", err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_mirrors WHERE repo_id = $1`, e.repoID).Scan(&n); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("push mirrors left after the repo was deleted: %d", n)
	}
}

func TestPushMirrorSync_FailsAgainstAnUnreachableRemote(t *testing.T) {
	e := newMirrorEnv(t, true)
	e.seedPushHistory(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	m := e.pushMirror(t, service.PushMirrorInput{RemoteURL: gone.URL + "/backup.git"})

	if _, err := e.svc.PushMirror.Sync(context.Background(), m); err == nil {
		t.Fatal("Sync to a closed server succeeded")
	}
}

func (e mirrorEnv) runPushLoop(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.svc.PushMirror.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Run did not return after its context was cancelled")
		}
	})
}

var _ = store.ErrPushMirrorLimit

func TestPushMirrorCreate_RefusesATokenOverPlainHTTP(t *testing.T) {
	ctx := context.Background()
	strict := newMirrorEnv(t, false)
	_, err := strict.svc.PushMirror.Create(ctx, strict.repoID, strict.ownerID, service.PushMirrorInput{
		RemoteURL: "http://example.com/backup.git", AuthUsername: "bot", AuthToken: "secret"})
	var urlErr *service.PushMirrorURLError
	if !errors.As(err, &urlErr) || !strings.Contains(err.Error(), "https") {
		t.Fatalf("Create with a token over http = %v, want an https refusal", err)
	}
	if _, err := strict.svc.PushMirror.Create(ctx, strict.repoID, strict.ownerID, service.PushMirrorInput{
		RemoteURL: "http://example.com/public.git"}); err != nil {
		t.Errorf("Create over http with no token = %v, want nil", err)
	}
}
