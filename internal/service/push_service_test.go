package service_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type pushFixture struct {
	svcs   *service.Services
	repo   *model.Repository
	actor  service.CloseActor
	author service.GitAuthor
	db     *sql.DB
	hits   *atomic.Int32
	count  func(query string) int
	root   string
}

func newPushFixture(t *testing.T) pushFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	svcs := service.New(store.New(db), &config.Config{
		Git:            config.GitConfig{ReposRoot: root},
		Webhook:        config.WebhookConfig{AllowLocalNetworks: true},
		SecretScanning: config.SecretScanningConfig{PushTimeout: time.Minute, MaxBlobs: 100, MaxBlobBytes: 1 << 20, BackfillMaxBlobs: 1000},
	})
	sfx := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, sfx)
	owner := "testuser_" + sfx
	repoID := testutil.SeedRepo(t, db, userID, owner, sfx)
	repo, err := store.NewRepoStore(db).GetByID(context.Background(), repoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gogit.PlainInit(filepath.Join(root, owner, repo.Name+".git"), true); err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cloudzilla-Event") == "push" {
			hits.Add(1)
		}
	}))
	t.Cleanup(hook.Close)
	if _, err := svcs.Webhook.Create(context.Background(), repoID, hook.URL, "", "push"); err != nil {
		t.Fatal(err)
	}
	return pushFixture{
		svcs: svcs, repo: repo, db: db, hits: &hits, root: root,
		actor:  service.CloseActor{UserID: userID, Username: owner},
		author: service.GitAuthor{Name: owner, Email: owner + "@example.test"},
		count: func(q string) int {
			var n int
			if err := db.QueryRow(q, repoID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		},
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

const pushEvents = `SELECT count(*) FROM events WHERE repo_id = $1 AND event_type = 'push'`

func TestAfterWebCommit_RunsWhatAPushRuns(t *testing.T) {
	f := newPushFixture(t)
	upd, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", "go.mod", []byte("module x\n"), f.author, "Add go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if upd.Branch != "main" || !upd.Old.IsZero() || upd.New.IsZero() {
		t.Fatalf("first commit of an empty repo = %+v, want a create on main", upd)
	}

	f.svcs.Push.AfterWebCommit(context.Background(), f.repo, f.actor, upd)

	eventually(t, "the push webhook", func() bool { return f.hits.Load() == 1 })
	eventually(t, "the push activity event", func() bool { return f.count(pushEvents) == 1 })
}

func TestAfterWebCommit_NoActorSkipsActivity(t *testing.T) {
	f := newPushFixture(t)
	upd, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", "a.txt", []byte("a\n"), f.author, "Add a")
	if err != nil {
		t.Fatal(err)
	}

	f.svcs.Push.AfterWebCommit(context.Background(), f.repo, service.CloseActor{}, upd)

	eventually(t, "the push webhook", func() bool { return f.hits.Load() == 1 })
	time.Sleep(200 * time.Millisecond)
	if n := f.count(pushEvents); n != 0 {
		t.Errorf("a push with no human actor recorded %d activity events, want 0", n)
	}
}

func TestAfterWebCommit_UpdatesAnOpenPullRequestsHead(t *testing.T) {
	f := newPushFixture(t)
	if _, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", "a.txt", []byte("a\n"), f.author, "Add a"); err != nil {
		t.Fatal(err)
	}
	pull := &model.PullRequest{RepoID: f.repo.ID, AuthorID: f.actor.UserID, Title: "p", HeadBranch: "topic", BaseBranch: "main", State: model.PRStateOpen}
	if err := store.NewPullStore(f.db).Create(context.Background(), pull); err != nil {
		t.Fatal(err)
	}
	upd, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "topic", "b.txt", []byte("b\n"), f.author, "Add b")
	if err != nil {
		t.Fatal(err)
	}

	f.svcs.Push.AfterWebCommit(context.Background(), f.repo, f.actor, upd)

	eventually(t, "the pull request's head SHA", func() bool {
		var sha sql.NullString
		if err := f.db.QueryRow(`SELECT head_sha FROM pull_requests WHERE id = $1`, pull.ID).Scan(&sha); err != nil {
			t.Fatal(err)
		}
		return sha.String == upd.New.String()
	})
}

func TestAfterWebCommit_ClosesIssuesNamedByTheCommit(t *testing.T) {
	f := newPushFixture(t)
	if _, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", "a.txt", []byte("a\n"), f.author, "Add a"); err != nil {
		t.Fatal(err)
	}
	var issueID int64
	if err := f.db.QueryRow(
		`INSERT INTO issues (repo_id, number, author_id, title, body, state) VALUES ($1, 1, $2, 'i', '', 'open') RETURNING id`,
		f.repo.ID, f.actor.UserID,
	).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	upd, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", "b.txt", []byte("b\n"), f.author, "Fixes #1")
	if err != nil {
		t.Fatal(err)
	}

	f.svcs.Push.AfterWebCommit(context.Background(), f.repo, f.actor, upd)

	eventually(t, "the issue to close", func() bool {
		var state string
		if err := f.db.QueryRow(`SELECT state FROM issues WHERE id = $1`, issueID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return model.IssueState(state) == model.IssueStateClosed
	})
}

type packedPushFixture struct {
	pushFixture
	t      *testing.T
	gitDir string
}

func newPackedPushFixture(t *testing.T) packedPushFixture {
	t.Helper()
	f := packedPushFixture{pushFixture: newPushFixture(t), t: t}
	f.gitDir = filepath.Join(f.root, f.repo.OwnerName, f.repo.Name+".git")
	f.author.Email = f.actor.Username + "@test.invalid"
	f.commit("a.txt", "a\n", "Add a")
	// go-git reads the index of every pack at the first packed object, so many packs keep a second reader waiting longer.
	for i := range 100 {
		other := memory.NewStorage()
		testutil.WriteCommit(t, other, fmt.Sprintf("Unrelated %d", i))
		if err := packfile.UpdateObjectStorage(f.git().Storer, bytes.NewReader(testutil.PackAll(t, other))); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f packedPushFixture) git() *gogit.Repository {
	f.t.Helper()
	git, err := gogit.PlainOpen(f.gitDir)
	if err != nil {
		f.t.Fatal(err)
	}
	return git
}

func (f packedPushFixture) commit(path, content, message string) service.RefUpdate {
	f.t.Helper()
	upd, err := f.svcs.Code.CommitFile(context.Background(), service.FullViewOf(f.repo.OwnerName, f.repo.Name), "main", path, []byte(content), f.author, message)
	if err != nil {
		f.t.Fatal(err)
	}
	return upd
}

// commitOnPacked makes the only loose objects those of a commit that closes issue n and adds a secret.
func (f packedPushFixture) commitOnPacked(n int) service.RefUpdate {
	f.t.Helper()
	loose, err := filepath.Glob(filepath.Join(f.gitDir, "objects", "[0-9a-f][0-9a-f]"))
	if err != nil {
		f.t.Fatal(err)
	}
	git := f.git()
	if err := packfile.UpdateObjectStorage(git.Storer, bytes.NewReader(testutil.PackAll(f.t, git.Storer))); err != nil {
		f.t.Fatal(err)
	}
	for _, dir := range loose {
		if err := os.RemoveAll(dir); err != nil {
			f.t.Fatal(err)
		}
	}
	if _, err := f.db.Exec(`INSERT INTO issues (repo_id, number, author_id, title, body, state) VALUES ($1, $2, $3, 'i', '', 'open')`,
		f.repo.ID, n, f.actor.UserID); err != nil {
		f.t.Fatal(err)
	}
	return f.commit("b.txt", fmt.Sprintf("AKIA"+"IOSFODNN7EXAMPQ%d\n", n+1), fmt.Sprintf("Fixes #%d", n))
}

func (f packedPushFixture) wantAfterPushes(n int) {
	f.t.Helper()
	if err := concurrency.Wait(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	for _, c := range []struct{ what, query string }{
		{"push events", pushEvents},
		{"closed issues", `SELECT count(*) FROM issues WHERE repo_id = $1 AND state = 'closed'`},
		{"counted commits", `SELECT count(*) FROM commits_ingested WHERE repo_id = $1`},
		{"secret alerts", `SELECT count(*) FROM secret_scan_alerts WHERE repo_id = $1`},
	} {
		if got := f.count(c.query); got != n {
			f.t.Errorf("after push %d: %d %s, want %d", n, got, c.what, n)
		}
	}
}

func TestAfterWebCommit_EveryJobReadsAPackedParent(t *testing.T) {
	f := newPackedPushFixture(t)
	pushed := make(chan int, 5)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var payload struct {
			Commits []json.RawMessage `json:"commits"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		pushed <- len(payload.Commits)
	}))
	t.Cleanup(hook.Close)
	if _, err := f.svcs.Webhook.Create(context.Background(), f.repo.ID, hook.URL, "", "push"); err != nil {
		t.Fatal(err)
	}

	for n := 1; n <= 5; n++ {
		f.svcs.Push.AfterWebCommit(context.Background(), f.repo, f.actor, f.commitOnPacked(n))
		f.wantAfterPushes(n)
		select {
		case got := <-pushed:
			if got != 1 {
				t.Errorf("push %d: the webhook names %d commits, want 1", n, got)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("push %d: no webhook", n)
		}
	}
}

// The webhook payloads read only loose commits here, so no pack index is loaded before the jobs start.
func TestAfterPush_JobsDoNotShareARepository(t *testing.T) {
	f := newPackedPushFixture(t)
	main, topic := plumbing.NewBranchReferenceName("main"), plumbing.NewBranchReferenceName("topic")
	for n := 1; n <= 5; n++ {
		upd := f.commitOnPacked(n)
		git := f.git()
		root := testutil.WriteCommit(t, git.Storer, fmt.Sprintf("Topic %d", n))
		scan := f.svcs.PushScan.ForCommit(f.repo, git, f.actor.UserID, upd.New)
		f.svcs.Push.AfterPush(f.repo, git, f.actor, []*packp.Command{
			{Name: main, Old: upd.Old, New: upd.New},
			{Name: topic, New: root},
		}, scan, map[plumbing.ReferenceName]bool{main: true})
		f.wantAfterPushes(n)
	}
}

func TestAfterWebCommit_HistoryScanFindsWhatTheScanAfterThePushMissed(t *testing.T) {
	f := newPackedPushFixture(t)
	const alerts = `SELECT count(*) FROM secret_scan_alerts WHERE repo_id = $1`
	f.svcs.PushScan.WithScanner(func(*secretscan.Ruleset, string, []byte, int) ([]secretscan.Finding, error) {
		return nil, plumbing.ErrObjectNotFound
	})
	f.svcs.Push.AfterWebCommit(context.Background(), f.repo, f.actor, f.commitOnPacked(1))
	if err := concurrency.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.count(alerts); got != 0 {
		t.Fatalf("%d alerts from a scan that failed, want 0", got)
	}

	if scan, err := f.svcs.SecretScan.HistoryScan(context.Background(), f.repo.ID); err != nil || scan.State != "pending" {
		t.Fatalf("history scan = %q, %v, want it queued", scan.State, err)
	}
	if _, _, err := f.svcs.SecretScan.ScanRepo(context.Background(), f.repo); err != nil {
		t.Fatal(err)
	}
	if got := f.count(alerts); got != 1 {
		t.Errorf("%d alerts after the history scan, want 1", got)
	}
}
