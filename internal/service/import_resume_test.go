package service_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type importServer struct {
	t    *testing.T
	db   *sql.DB
	root string
	box  *secretbox.Box
}

func newImportServer(t *testing.T, key string) *importServer {
	t.Helper()
	box, err := secretbox.New([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	// Taking over jobs reads the whole table, so another package's jobs must not be in it.
	return &importServer{t: t, db: testutil.OpenFreshTestDB(t), root: t.TempDir(), box: box}
}

func (s *importServer) boot() (*service.ImportService, *service.RepoService) {
	git := config.GitConfig{ReposRoot: s.root}
	repos := service.NewRepoService(store.NewRepoStore(s.db), store.NewUserStore(s.db), store.NewOrgStore(s.db), nil, nil, git)
	imports := service.NewImportService(repos, store.NewImportStore(s.db), git,
		config.ImportConfig{AllowLocalNetworks: true, Timeout: time.Minute}).WithSecrets(s.box)
	s.t.Cleanup(func() { stopImports(s.t, imports) })
	return imports, repos
}

func stopImports(t *testing.T, imports *service.ImportService) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	imports.Shutdown(ctx)
	if ctx.Err() != nil {
		t.Error("imports did not stop")
	}
}

func startTakeover(t *testing.T, imports *service.ImportService) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go imports.Run(ctx)
}

func TestImport_ARestartDuringTheCloneStartsItAgain(t *testing.T) {
	srv := newImportServer(t, strings.Repeat("k", 32))
	uid, uname := seedImportUser(t, srv.db)
	cloneURL, release := gatedImportSource(t)
	ctx := context.Background()

	first, _ := srv.boot()
	job, err := first.Start(ctx, uid, uname, service.ImportRequest{CloneURL: cloneURL, Name: "again", AuthUsername: "a", AuthToken: "s3cret"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopImports(t, first)
	if got, err := first.Get(ctx, uid, job.ID); err != nil || got.Finished() {
		t.Fatalf("after shutdown: %+v, %v", got, err)
	}
	release()

	second, repos := srv.boot()
	startTakeover(t, second)
	if got := waitImport(t, second, uid, job.ID); got.Status != service.ImportDone {
		t.Fatalf("status %s: %s", got.Status, got.Error)
	}
	if _, err := repos.Get(ctx, uname, "again"); err != nil {
		t.Errorf("repository: %v", err)
	}
	assertNoStoredToken(t, srv.db, job.ID)
}

func TestImport_ARestartWithoutAKeyPausesAJobThatHadAToken(t *testing.T) {
	srv := newImportServer(t, "")
	uid, uname := seedImportUser(t, srv.db)
	cloneURL, _ := gatedImportSource(t)
	first, _ := srv.boot()
	job, err := first.Start(context.Background(), uid, uname, service.ImportRequest{CloneURL: cloneURL, Name: "lost", AuthUsername: "a", AuthToken: "s3cret"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	assertNoStoredToken(t, srv.db, job.ID)
	stopImports(t, first)

	second, _ := srv.boot()
	startTakeover(t, second)
	if got := waitImport(t, second, uid, job.ID); got.Status != service.ImportPaused || !strings.Contains(got.Error, "token") {
		t.Errorf("got %s %q, want paused for the token", got.Status, got.Error)
	}
}

func TestImport_TakeoverLeavesARunningJobAlone(t *testing.T) {
	srv := newImportServer(t, "")
	uid, uname := seedImportUser(t, srv.db)
	cloneURL, release := gatedImportSource(t)
	first, _ := srv.boot()
	job, err := first.Start(context.Background(), uid, uname, service.ImportRequest{CloneURL: cloneURL, Name: "held"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	claimed, err := store.NewImportStore(srv.db).ClaimAbandoned(context.Background(), "thief", time.Minute, 10)
	if err != nil || len(claimed) != 0 {
		t.Errorf("claimed %+v, %v; want nothing", claimed, err)
	}
	release()
	if got := waitImport(t, first, uid, job.ID); got.Status != service.ImportDone {
		t.Errorf("status %s: %s", got.Status, got.Error)
	}
}

func TestImport_ACrashBetweenRowAndContentIsUndone(t *testing.T) {
	srv := newImportServer(t, "")
	uid, uname := seedImportUser(t, srv.db)
	ctx := context.Background()
	imports, repos := srv.boot()
	half, err := repos.Create(ctx, uid, uname, "half", "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(srv.root, uname, "half.git")
	if err := os.RemoveAll(gitDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, srv.db, `INSERT INTO imports (id, user_id, repo_id, source_url, owner_id, owner_name, name, stage)
		VALUES ('crashed', $1, $2, $3, $1, $4, 'half', 'publish')`,
		uid, half.ID, testutil.ServeGitHTTP(t, testutil.SeedSourceRepo(t).Dir, "", ""), uname)
	startTakeover(t, imports)
	if got := waitImport(t, imports, uid, "crashed"); got.Status != service.ImportDone {
		t.Fatalf("status %s: %s", got.Status, got.Error)
	}
	repo, err := repos.Get(ctx, uname, "half")
	if err != nil || repo.ID == half.ID || repo.DefaultBranch != "develop" {
		t.Errorf("repo = %+v, %v; want the imported one", repo, err)
	}
}

func TestImport_ACrashAfterTheContentArrivedKeepsTheRepository(t *testing.T) {
	srv := newImportServer(t, "")
	uid, uname := seedImportUser(t, srv.db)
	ctx := context.Background()
	imports, repos := srv.boot()
	live, err := repos.Create(ctx, uid, uname, "before", "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, srv.db, `INSERT INTO imports (id, user_id, repo_id, source_url, owner_id, owner_name, name, stage)
		VALUES ('crashed', $1, $2, $3, $1, $4, 'before', 'publish')`,
		uid, live.ID, testutil.ServeGitHTTP(t, testutil.SeedSourceRepo(t).Dir, "", ""), uname)
	if err := repos.RenameRepo(ctx, live, uid, "after"); err != nil {
		t.Fatal(err)
	}
	startTakeover(t, imports)
	if got := waitImport(t, imports, uid, "crashed"); got.Status != service.ImportDone {
		t.Fatalf("status %s: %s", got.Status, got.Error)
	}
	if repo, err := repos.Get(ctx, uname, "after"); err != nil || repo.ID != live.ID {
		t.Errorf("repo = %+v, %v; want the renamed one untouched", repo, err)
	}
	if _, err := repos.Get(ctx, uname, "before"); err == nil {
		t.Error("the import ran again under the old name")
	}
}

func TestImport_AnImporterWithoutAccessSeesNothingButCanCancel(t *testing.T) {
	srv := newImportServer(t, "")
	uid, _ := seedImportUser(t, srv.db)
	otherID, other := seedImportUser(t, srv.db)
	ctx := context.Background()
	imports, repos := srv.boot()
	repo, err := repos.Create(ctx, otherID, other, "private", "", true, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, srv.db, `INSERT INTO imports (id, user_id, repo_id, source_url, owner_id, owner_name, name, stage, lease_until)
		VALUES ('moved', $1, $2, 'https://example.test/x', $1, 'x', 'x', 'published', NOW() + interval '1 hour')`, uid, repo.ID)
	if _, err := imports.Get(ctx, uid, "moved"); !errors.Is(err, service.ErrImportNotFound) {
		t.Errorf("Get: %v, want ErrImportNotFound", err)
	}
	if _, err := imports.Get(ctx, otherID, "moved"); err != nil {
		t.Errorf("Get as the owner: %v", err)
	}
	if err := imports.Cancel(ctx, uid, "moved"); err != nil {
		t.Errorf("Cancel: %v", err)
	}
}

func TestImport_CancelDuringTheCloneCreatesNothing(t *testing.T) {
	srv := newImportServer(t, strings.Repeat("k", 32))
	uid, uname := seedImportUser(t, srv.db)
	cloneURL, _ := gatedImportSource(t)
	ctx := context.Background()
	imports, repos := srv.boot()
	job, err := imports.Start(ctx, uid, uname, service.ImportRequest{CloneURL: cloneURL, Name: "stopped", AuthUsername: "a", AuthToken: "s3cret"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := imports.Cancel(ctx, uid+1000, job.ID); !errors.Is(err, service.ErrImportNotFound) {
		t.Errorf("a stranger's cancel: %v, want ErrImportNotFound", err)
	}
	if err := imports.Cancel(ctx, uid, job.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if got := waitImport(t, imports, uid, job.ID); got.Status != service.ImportCancelled {
		t.Errorf("status %s: %s", got.Status, got.Error)
	}
	if _, err := repos.Get(ctx, uname, "stopped"); err == nil {
		t.Error("a cancelled import created a repository")
	}
	if _, err := os.Stat(filepath.Join(srv.root, ".import-tmp", job.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp clone left behind: %v", err)
	}
	assertNoStoredToken(t, srv.db, job.ID)
}

func TestImport_SweepEndsPausedJobs(t *testing.T) {
	srv := newImportServer(t, "")
	uid, uname := seedImportUser(t, srv.db)
	ctx := context.Background()
	imports, repos := srv.boot()
	repo, err := repos.Create(ctx, uid, uname, "partial", "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, srv.db, `INSERT INTO imports (id, user_id, repo_id, source_url, owner_name, name, status, finished_at) VALUES
		('old', $1, $2, 'https://example.com/a', $3, 'partial', 'paused', NOW() - INTERVAL '8 days'),
		('new', $1, $2, 'https://example.com/a', $3, 'partial', 'paused', NOW() - INTERVAL '6 days')`, uid, repo.ID, uname)
	if err := store.NewImportStore(srv.db).Sweep(ctx, 7*24*time.Hour, 24*time.Hour, 20); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]service.ImportStatus{"old": service.ImportDone, "new": service.ImportPaused} {
		if got, err := imports.Get(ctx, uid, id); err != nil || got.Status != want {
			t.Errorf("%s = %s, %v; want %s", id, got.Status, err, want)
		}
	}
}

func assertNoStoredToken(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	var stored bool
	if err := db.QueryRow(`SELECT token_enc IS NOT NULL FROM imports WHERE id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored {
		t.Error("the token is still stored")
	}
}
