package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	fake "github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (f *importFixture) retry(t *testing.T, id string, req RetryRequest) ImportJob {
	t.Helper()
	if _, err := f.imports.Retry(context.Background(), f.userID, id, req); err != nil {
		t.Fatal(err)
	}
	return f.finish(t, id)
}

func TestImport_RetryBringsOnlyWhatIsMissing(t *testing.T) {
	const upload = "/uploads/0123456789abcdef0123456789abcdef/shot.png"
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := gitlabThings(t)
	issue := func(n int, title, body string) obj {
		return obj{"iid": n, "title": title, "description": body, "state": "opened", "author": glUser(1, "octo-alice"), "created_at": day(5), "updated_at": day(5),
			"web_url": fmt.Sprintf("%s/octo/rocket/-/issues/%d", src.URL, n)}
	}
	src.Set(glRepo+"/issues", []obj{issue(3, "Three", "![a]("+upload+") and ![b](/uploads/ffffffffffffffffffffffffffffffff/lost.png)"), issue(4, "Four", ""), issue(5, "Five", "")})
	src.Set(glRepo+"/issues/4/notes", []obj{})
	var fixed atomic.Bool
	var token atomic.Value
	src.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/api/") && fixed.Load() {
			var enc []byte
			_ = f.db.QueryRow(`SELECT token_enc FROM imports WHERE user_id = $1`, f.userID).Scan(&enc)
			token.Store(string(enc))
		}
		if !fixed.Load() && strings.HasSuffix(r.URL.Path, "/issues/3/notes") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		if !fixed.Load() && strings.HasSuffix(r.URL.Path, "/issues") && r.URL.Query().Get("page") == "2" {
			// Someone here takes the number of an issue that is still to come.
			fake.Exec(t, f.db, `INSERT INTO issues (repo_id, number, author_id, title, body) SELECT id, 5, owner_id, 'Ours', '' FROM repositories WHERE owner_id = $1 ON CONFLICT DO NOTHING`, f.userID)
		}
		return false
	})
	job := f.finish(t, f.start(t, src, model.ImportProviderGitLab, nil).ID)
	repo := *job.RepoID
	wantRows(t, "first problems", rows(t, f.db, `SELECT kind, split_part(source_key, ':', 2), reason FROM import_items WHERE repo_id = $1 AND state = 'problem' ORDER BY 1, 2`, repo),
		"image | 3 | An image couldn't be fetched, so it still links to the source.", "image | 3 | An image couldn't be fetched, so it still links to the source.",
		"issue |  | It couldn't be saved here.", "talk | 3 | Its comments couldn't be read.")
	report, err := f.imports.Report(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(report.Counts, func(c model.ImportCount) bool { return c.Kind == model.ImportIssue }); report.TotalProblems != 4 || i < 0 ||
		report.Counts[i] != (model.ImportCount{Kind: model.ImportIssue, Done: 2, Problems: 1}) {
		t.Errorf("report %+v", report)
	}

	fake.Exec(t, f.db, `DELETE FROM issues WHERE repo_id = $1 AND number IN (4, 5)`, repo)
	fake.Exec(t, f.db, `UPDATE issues SET title = 'Edited', body = body || ' and more' WHERE repo_id = $1 AND number = 3`, repo)
	src.Set(glRepo+"/issues", []obj{issue(3, "Changed there", "gone"), issue(4, "Four", ""), issue(5, "Five", "")})
	src.Handle(glRepo+upload, serveBytes(onePixel(t)))
	fixed.Store(true)

	if _, err := f.imports.Retry(ctx, f.userID, job.ID, RetryRequest{}); !errors.Is(err, ErrImportTokenAgain) {
		t.Errorf("without a token: %v", err)
	}
	if _, err := f.imports.Retry(ctx, fake.SeedUser(t, f.db, fake.UniqueSuffix(t)), job.ID, RetryRequest{AuthToken: "s3cret"}); !errors.Is(err, ErrImportNotFound) {
		t.Errorf("by a stranger: %v", err)
	}
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "wrong"}); got.Status != ImportPaused || got.Error != "GitLab refused the token." || got.HasToken {
		t.Errorf("with a wrong token: %s, %s", got.Status, got.Error)
	}
	got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	if got.Status != ImportDone || got.HasToken || got.TokenAccount != "77" || got.NumberFloor != 41 {
		t.Errorf("retried: %+v", got)
	}
	if enc, _ := token.Load().(string); enc == "" || strings.Contains(enc, "s3cret") {
		t.Errorf("token during the retry: %q", enc)
	}
	bodies := rows(t, f.db, `SELECT number, title, regexp_replace(body, '/attachments/[^)]*', 'HERE') FROM issues WHERE repo_id = $1 ORDER BY number`, repo)
	wantRows(t, "issues", bodies, "3 | Edited | ![a](HERE) and ![b]("+src.URL+"/octo/rocket/uploads/ffffffffffffffffffffffffffffffff/lost.png) and more", "5 | Five | ")
	wantRows(t, "comments", rows(t, f.db, `SELECT i.number, c.body FROM comments c JOIN issues i ON i.id = c.issue_id WHERE c.repo_id = $1 ORDER BY 1`, repo), "3 | Mine too", "5 | Quietly")
	wantRows(t, "problems", rows(t, f.db, `SELECT kind, reason FROM import_items WHERE repo_id = $1 AND state = 'problem'`, repo),
		"image | An image couldn't be fetched, so it still links to the source.")

	src.Handle(glRepo+"/uploads/ffffffffffffffffffffffffffffffff/", serveBytes(onePixel(t)))
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	if ok, err := f.imports.CanRetry(ctx, got, f.userID); err != nil || ok {
		t.Errorf("a complete import offers a retry: %v, %v", ok, err)
	}
	if _, err := f.imports.Retry(ctx, f.userID, job.ID, RetryRequest{AuthToken: "s3cret"}); !errors.Is(err, ErrImportNotRetryable) {
		t.Errorf("a complete import: %v", err)
	}
}

func TestImport_AnEndlessSourceStopsAtTheLimit(t *testing.T) {
	cfg := localImports
	cfg.MaxRecords = 10
	f := newImportFixture(t, cfg)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Set(ghRepo+"/labels", []obj{})
	src.Set(ghRepo+"/issues/comments", []obj{})
	endless := func(kind string, item func(n int) string) {
		page := 0
		src.Handle(ghRepo+kind, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			page++
			if r.URL.Query().Get("sort") != "created" || r.URL.Query().Get("direction") != "desc" {
				w.Header().Set("Link", fmt.Sprintf(`<%s%s%s?page=%d>; rel="next"`, src.URL, ghRepo, kind, page+1))
			}
			_, _ = fmt.Fprintf(w, "[%s]", item(page))
		}))
	}
	for name, item := range map[string]func(n int) string{
		"records":         func(n int) string { return fmt.Sprintf(`{"id": %d, "name": "label %d"}`, n, n) },
		"nothing":         func(int) string { return "" },
		"the same record": func(int) string { return `{"id": 1, "name": "again"}` },
	} {
		t.Run(name, func(t *testing.T) {
			endless("/labels", item)
			job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Name = strings.ReplaceAll(name, " ", "-") }).ID)
			if job.Status != ImportDone {
				t.Fatalf("%s: %s", job.Status, job.Error)
			}
			wantRows(t, "report", rows(t, f.db, itemRows, *job.RepoID),
				"limit | * | problem | The import stopped after 10 records, the most that this server reads (import.max_records). The rest is missing.")
			if n := rows(t, f.db, `SELECT COUNT(*) <= 10 FROM labels WHERE repo_id = $1`, *job.RepoID)[0]; n != "true" {
				t.Error("more labels than the limit")
			}
		})
	}
}

func TestImport_ARetryConfirmsAPublicRepository(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, true)
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Private, r.Issues, r.Releases = false, false, true }).ID)
	if job.Status != ImportPaused || job.RepoID != nil {
		t.Fatalf("%s: %s", job.Status, job.Error)
	}
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"}); got.Status != ImportPaused {
		t.Errorf("unconfirmed: %s", got.Status)
	}
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret", PublicConfirmed: true}); got.Status != ImportDone || got.RepoID == nil {
		t.Errorf("confirmed: %s, %s", got.Status, got.Error)
	}
}

func TestImport_ASourceThatTurnedPrivateAsksBeforeARetryGoesOn(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Handle(ghRepo+"/releases", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Private, r.Issues, r.Releases = false, false, true }).ID)
	if job.Status != ImportDone {
		t.Fatalf("%s: %s", job.Status, job.Error)
	}
	src.Set(ghRepo, obj{"private": true})
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"}); got.Status != ImportPaused {
		t.Errorf("went on: %s", got.Status)
	}
}

func TestImport_StopsWhenTheImporterLosesTheRepository(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := githubThings(t)
	other := fake.SeedUser(t, f.db, fake.UniqueSuffix(t))
	src.Before(func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/labels") {
			fake.Exec(t, f.db, `UPDATE repositories SET owner_id = $2 WHERE owner_id = $1`, f.userID, other)
		}
		return false
	})
	job := f.start(t, src, model.ImportProviderGitHub, nil)
	for {
		got, err := f.store.Get(context.Background(), job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Finished() || got.Status == ImportPaused {
			if got.Status != ImportPaused || !strings.Contains(got.Error, "can't write") {
				t.Errorf("%s: %s", got.Status, got.Error)
			}
			break
		}
	}
	if _, err := f.imports.Retry(context.Background(), f.userID, job.ID, RetryRequest{AuthToken: "s3cret"}); !errors.Is(err, ErrImportNotFound) {
		t.Errorf("retry: %v", err)
	}
}

func TestImport_CancellingAPausedImportCounts(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, true)
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Private = false }).ID)
	cancelled := metrics.Imports.WithLabelValues("cancelled")
	before := testutil.ToFloat64(cancelled)
	for range 2 {
		if err := f.imports.Cancel(context.Background(), f.userID, job.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := testutil.ToFloat64(cancelled) - before; got != 1 {
		t.Errorf("counted %v times", got)
	}
}

func TestImport_ARetryAfterACrashChecksTheSourceToo(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Private, r.Issues, r.Releases = false, false, true }).ID)
	fake.Exec(t, f.db, `UPDATE imports SET status = 'paused', stage = 'publish' WHERE id = $1`, job.ID)
	src.Set(ghRepo, obj{"private": true})
	if got := f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"}); got.Status != ImportPaused || !strings.Contains(got.Error, "Confirm") {
		t.Errorf("went on: %s, %s", got.Status, got.Error)
	}
}
