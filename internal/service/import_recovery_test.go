package service

import (
	"context"
	"io"
	"testing"
	"time"

	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestImport_AFailedMoveIntoPlaceIsReported(t *testing.T) {
	orig := cloneImport
	t.Cleanup(func() { cloneImport = orig })
	cloneImport = func(context.Context, string, string, transport.AuthMethod, gittransport.PackLimits, io.Writer, ...gitconfig.RefSpec) (string, error) {
		return "main", nil
	}
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, nil).ID)
	if job.Status != ImportFailed || job.Error == "" || job.RepoID != nil {
		t.Errorf("job = %+v", job)
	}
	if _, err := f.repos.Get(context.Background(), f.user, "rocket"); err == nil {
		t.Error("an empty repository was left behind")
	}
}

func TestImport_ARestartAfterTheLimitStillReportsIt(t *testing.T) {
	cfg := localImports
	cfg.MaxRecords = 1
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), cfg)
	src := githubThings(t)
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, nil).ID)
	testutil.Exec(t, f.db, `UPDATE imports SET status = 'running', stage = 'people', finished_at = NULL, lease_until = NULL WHERE id = $1`, job.ID)
	f.imports.takeOver(context.Background())
	job = f.finish(t, job.ID)
	if ok, err := f.imports.CanRetry(context.Background(), job, f.userID); err != nil || !ok || job.Status != ImportDone {
		t.Errorf("%s %q, retry offered: %v, %v", job.Status, job.Error, ok, err)
	}
}

func TestImport_ARetryAsksAgainOnceTheRepositoryIsPublic(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, true)
	src.Set(ghRepo+"/labels", []obj{})
	src.Set(ghRepo+"/milestones", []obj{})
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, nil).ID)
	testutil.Exec(t, f.db, `UPDATE repositories SET private = FALSE WHERE id = $1`, *job.RepoID)
	testutil.Exec(t, f.db, `UPDATE imports SET status = 'cancelled' WHERE id = $1`, job.ID)

	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"}); got.Status != ImportPaused || !got.AsksPublic() {
		t.Errorf("%s %q, asks %v", got.Status, got.Error, got.AsksPublic())
	}
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret", PublicConfirmed: true}); got.Status != ImportDone {
		t.Errorf("confirmed: %s %q", got.Status, got.Error)
	}
}

func TestImport_PausedJobsWithoutARepositoryAreCapped(t *testing.T) {
	f := newImportFixture(t, localImports)
	testutil.Exec(t, f.db, `INSERT INTO imports (id, user_id, source_url, owner_name, name, status, finished_at)
		SELECT 'capped-' || $1::bigint || '-' || n, $1, 'https://example.test/a', 'x', 'x', 'paused', NOW() - n * INTERVAL '1 minute' FROM generate_series(1, 5) n`, f.userID)
	if err := store.NewImportStore(f.db).Sweep(context.Background(), 7*24*time.Hour, 24*time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "kept", rows(t, f.db, `SELECT right(id, 1) FROM imports WHERE user_id = $1 ORDER BY id`, f.userID), "1", "2")
}

func TestCheckMetadataRequest_NamesGitHubByItsCanonicalHost(t *testing.T) {
	job := model.Import{SourceURL: "https://www.github.com/octo/rocket", Issues: true}
	if err := (&ImportService{}).checkMetadataRequest(&job, ImportRequest{AuthToken: "x"}); err != nil || job.SourceURL != "https://github.com/octo/rocket" {
		t.Errorf("source = %s, %v", job.SourceURL, err)
	}
}

func TestGitHubPullURL(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/acme/pull/issues/5#issuecomment-1": false,
		"https://github.com/pull/5/issues/5#issuecomment-1":    false,
		"https://github.com/acme/pull/pull/7#issuecomment-1":   true,
	} {
		if githubPullURLRe.MatchString(url) != want {
			t.Errorf("%s: want %v", url, want)
		}
	}
}
