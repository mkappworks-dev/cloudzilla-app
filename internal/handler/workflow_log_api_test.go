package handler_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// logEnv is a runner env with storage, a claimed Job and its per-job token.
type logAPIEnv struct {
	*runnerEnv
	spec *runnerapi.JobSpec
	run  int
}

func newLogAPIEnv(t *testing.T) *logAPIEnv {
	t.Helper()
	e := newRunnerEnv(t)
	backend, err := storage.NewLocal(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	e.svcs.WithStorage(backend)
	spec := e.claim(t, e.registerRunner(t, nil))
	return &logAPIEnv{runnerEnv: e, spec: spec, run: spec.RunNumber}
}

func (e *logAPIEnv) raw(t *testing.T, method, path, token, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

func (e *logAPIEnv) postLog(t *testing.T, token string, seq, step int, text string) *httptest.ResponseRecorder {
	return e.raw(t, http.MethodPost, fmt.Sprintf("%s?seq=%d&step=%d", jobPath(e.spec.JobID, "log"), seq, step), token, "text/plain", []byte(text))
}

func (e *logAPIEnv) base() string {
	return fmt.Sprintf("/%s/%s/actions/runs/%d", e.r.owner.name, e.r.name, e.run)
}

func (e *logAPIEnv) apiBase() string {
	return fmt.Sprintf("/api/repos/%s/%s/actions/runs/%d", e.r.owner.name, e.r.name, e.run)
}

func testZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("out/hello.txt")
	_, _ = f.Write([]byte("hello"))
	_ = zw.Close()
	return buf.Bytes()
}

func TestRunnerLog_PerJobTokenPostsChunksAndReadersPageByOffset(t *testing.T) {
	e := newLogAPIEnv(t)
	tok := e.spec.Token

	wantCode(t, e.postLog(t, tok, 0, 0, "one\ntwo\n"), http.StatusOK)
	wantCode(t, e.postLog(t, tok, 1, 1, "three\nfour\n"), http.StatusOK)

	logs := fmt.Sprintf("%s/jobs/%d/logs", e.apiBase(), e.spec.JobID)
	rr := e.raw(t, http.MethodGet, logs+"?offset=1&limit=2", e.r.owner.token, "", nil)
	wantCode(t, rr, http.StatusOK)
	page := decodeBody[struct {
		Offset     int      `json:"offset"`
		NextOffset int      `json:"next_offset"`
		TotalLines int      `json:"total_lines"`
		Lines      []string `json:"lines"`
		Complete   bool     `json:"complete"`
	}](t, rr)
	if page.Offset != 1 || page.NextOffset != 3 || page.TotalLines != 4 || strings.Join(page.Lines, "|") != "two|three" || page.Complete {
		t.Errorf("page = %+v", page)
	}

	dl := e.raw(t, http.MethodGet, fmt.Sprintf("%s/jobs/%d/log", e.base(), e.spec.JobID), e.r.owner.token, "", nil)
	wantCode(t, dl, http.StatusOK)
	if dl.Body.String() != "one\ntwo\nthree\nfour\n" || !strings.HasPrefix(dl.Header().Get("Content-Disposition"), "attachment") ||
		dl.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(dl.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("download = %q %v", dl.Body.String(), dl.Header())
	}
}

func TestRunnerLog_TokenRules(t *testing.T) {
	e := newLogAPIEnv(t)
	other := newLogAPIEnv(t)

	wantCode(t, e.postLog(t, "", 0, 0, "x\n"), http.StatusUnauthorized)
	wantCode(t, e.postLog(t, "czj_nope", 0, 0, "x\n"), http.StatusUnauthorized)
	wantCode(t, e.postLog(t, other.spec.Token, 0, 0, "x\n"), http.StatusForbidden)
	wantCode(t, e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "log")+"?step=0", e.spec.Token, "text/plain", []byte("x\n")), http.StatusBadRequest)

	// The token dies with the Job.
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "x\n"), http.StatusOK)
	if err := e.svcs.WorkflowRun.FinishJob(context.Background(), e.spec.JobID, "success", ""); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.postLog(t, e.spec.Token, 1, 0, "late\n"), http.StatusUnauthorized)
	wantCode(t, e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=a", e.spec.Token, "application/zip", testZip(t)), http.StatusUnauthorized)
}

func TestRunnerArtifact_UploadDownloadAndTheRules(t *testing.T) {
	e := newLogAPIEnv(t)
	z := testZip(t)

	rr := e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=dist", e.spec.Token, "application/zip", z)
	wantCode(t, rr, http.StatusCreated)
	art := decodeBody[runnerapi.ArtifactResponse](t, rr)
	if art.Name != "dist" || art.Size != int64(len(z)) {
		t.Errorf("artifact = %+v", art)
	}
	wantCode(t, e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=dist", e.spec.Token, "application/zip", z), http.StatusConflict)

	list := e.raw(t, http.MethodGet, e.apiBase()+"/artifacts", e.r.owner.token, "", nil)
	wantCode(t, list, http.StatusOK)
	if !strings.Contains(list.Body.String(), fmt.Sprintf(`"download_url":"%s/artifacts/%d"`, e.base(), art.ID)) || strings.Contains(list.Body.String(), "storage") {
		t.Errorf("list = %s", list.Body.String())
	}

	url := fmt.Sprintf("%s/artifacts/%d", e.base(), art.ID)
	dl := e.raw(t, http.MethodGet, url, e.r.owner.token, "", nil)
	wantCode(t, dl, http.StatusOK)
	h := dl.Header()
	if !bytes.Equal(dl.Body.Bytes(), z) || h.Get("Content-Disposition") != `attachment; filename="dist.zip"` || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || h.Get("Content-Type") != "application/zip" || !strings.Contains(h.Get("Cache-Control"), "private") {
		t.Errorf("headers = %v", h)
	}
}

func TestWorkflowArtifact_PrivateRepoGivesANonReaderTheSame404AsAMissingOne(t *testing.T) {
	e := newLogAPIEnv(t)
	rr := e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=dist", e.spec.Token, "application/zip", testZip(t))
	wantCode(t, rr, http.StatusCreated)
	id := decodeBody[runnerapi.ArtifactResponse](t, rr).ID
	if _, err := e.svcs.WorkflowLog.GetArtifact(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET private = true WHERE id = $1`, e.r.id)
	stranger := seedSignedInUser(t, e.db)

	existing := fmt.Sprintf("%s/artifacts/%d", e.base(), id)
	missing := fmt.Sprintf("%s/artifacts/%d", e.base(), id+9999)
	noRun := fmt.Sprintf("/%s/%s/actions/runs/%d/artifacts/%d", e.r.owner.name, e.r.name, e.run+50, id)
	jobLog := fmt.Sprintf("%s/jobs/%d/log", e.base(), e.spec.JobID)
	for name, tok := range map[string]string{"signed out": "", "stranger": stranger.token} {
		want := e.raw(t, http.MethodGet, missing, tok, "", nil)
		wantCode(t, want, http.StatusNotFound)
		for _, path := range []string{existing, noRun, jobLog} {
			got := e.raw(t, http.MethodGet, path, tok, "", nil)
			if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
				t.Errorf("%s GET %s = %d %q, want the missing artifact's 404 %q", name, path, got.Code, got.Body.String(), want.Body.String())
			}
		}
		api := e.raw(t, http.MethodGet, fmt.Sprintf("%s/jobs/%d/logs", e.apiBase(), e.spec.JobID), tok, "", nil)
		apiMissing := e.raw(t, http.MethodGet, fmt.Sprintf("/api/repos/%s/nosuchrepo/actions/runs/1/jobs/1/logs", e.r.owner.name), tok, "", nil)
		if api.Code != http.StatusNotFound || api.Body.String() != apiMissing.Body.String() {
			t.Errorf("%s log API = %d %q, want a missing repo's %d %q", name, api.Code, api.Body.String(), apiMissing.Code, apiMissing.Body.String())
		}
	}
	wantCode(t, e.raw(t, http.MethodGet, existing, e.r.owner.token, "", nil), http.StatusOK)
}

func TestRunnerArtifact_RefusalsNameTheLimit(t *testing.T) {
	e := newLogAPIEnv(t)
	big := bytes.Repeat([]byte{'z'}, 100<<20+1)
	rr := e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=big", e.spec.Token, "application/zip", big)
	wantCode(t, rr, http.StatusRequestEntityTooLarge)
	if !strings.Contains(rr.Body.String(), "100 MiB") || !strings.Contains(rr.Body.String(), "ci.max_artifact_bytes") {
		t.Errorf("body = %s", rr.Body.String())
	}
	for i := range 10 {
		wantCode(t, e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+fmt.Sprintf("?name=a%d", i), e.spec.Token, "application/zip", testZip(t)), http.StatusCreated)
	}
	rr = e.raw(t, http.MethodPost, jobPath(e.spec.JobID, "artifacts")+"?name=eleven", e.spec.Token, "application/zip", testZip(t))
	wantCode(t, rr, http.StatusUnprocessableEntity)
	var body map[string]string
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if !strings.Contains(body["error"], "at most 10 artifacts") || !strings.Contains(body["error"], "ci.max_artifacts_per_run") {
		t.Errorf("error = %q", body["error"])
	}
}

func TestWorkflowLogSearch_FindsLinesThroughBothRoutes(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "one\nTwo panic\n"), http.StatusOK)
	wantCode(t, e.postLog(t, e.spec.Token, 1, 0, "three\npanic again\n"), http.StatusOK)

	type result struct {
		Matches []struct {
			Line    int    `json:"line"`
			Snippet string `json:"snippet"`
		} `json:"matches"`
		Total  int  `json:"total"`
		Capped bool `json:"capped"`
	}
	for _, path := range []string{
		fmt.Sprintf("%s/jobs/%d/logs/search", e.apiBase(), e.spec.JobID),
		fmt.Sprintf("%s/jobs/%d/log-search", e.base(), e.spec.JobID),
	} {
		rr := e.raw(t, http.MethodGet, path+"?q=PANIC", e.r.owner.token, "", nil)
		wantCode(t, rr, http.StatusOK)
		got := decodeBody[result](t, rr)
		if got.Total != 2 || len(got.Matches) != 2 || got.Matches[0].Line != 2 || got.Matches[1].Line != 4 || got.Capped {
			t.Errorf("GET %s = %+v", path, got)
		}
		if cc := rr.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("Cache-Control = %q, want no-store", cc)
		}
		got = decodeBody[result](t, e.raw(t, http.MethodGet, path+"?q=PANIC&case=1", e.r.owner.token, "", nil))
		if got.Total != 0 {
			t.Errorf("match case: %+v", got)
		}
		got = decodeBody[result](t, e.raw(t, http.MethodGet, path+"?q=panic&limit=1", e.r.owner.token, "", nil))
		if len(got.Matches) != 1 || !got.Capped {
			t.Errorf("limit: %+v", got)
		}
		wantCode(t, e.raw(t, http.MethodGet, path+"?q=", e.r.owner.token, "", nil), http.StatusBadRequest)
		wantCode(t, e.raw(t, http.MethodGet, path+"?q="+strings.Repeat("x", 201), e.r.owner.token, "", nil), http.StatusBadRequest)
		wantCode(t, e.raw(t, http.MethodGet, path+"?q=x&limit=0", e.r.owner.token, "", nil), http.StatusBadRequest)
	}
}

func TestWorkflowLogSearch_NonReadersGetTheMissingRepos404(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "secret panic\n"), http.StatusOK)
	testutil.Exec(t, e.db, `UPDATE repositories SET private = true WHERE id = $1`, e.r.id)
	stranger := seedSignedInUser(t, e.db)

	api := fmt.Sprintf("%s/jobs/%d/logs/search?q=panic", e.apiBase(), e.spec.JobID)
	page := fmt.Sprintf("%s/jobs/%d/log-search?q=panic", e.base(), e.spec.JobID)
	for name, tok := range map[string]string{"signed out": "", "stranger": stranger.token} {
		missingAPI := e.raw(t, http.MethodGet, fmt.Sprintf("/api/repos/%s/nosuchrepo/actions/runs/1/jobs/1/logs/search?q=panic", e.r.owner.name), tok, "", nil)
		if got := e.raw(t, http.MethodGet, api, tok, "", nil); got.Code != http.StatusNotFound || got.Body.String() != missingAPI.Body.String() {
			t.Errorf("%s search API = %d %q, want %d %q", name, got.Code, got.Body.String(), missingAPI.Code, missingAPI.Body.String())
		}
		missingPage := e.raw(t, http.MethodGet, fmt.Sprintf("/%s/nosuchrepo/actions/runs/1/jobs/1/log-search?q=panic", e.r.owner.name), tok, "", nil)
		if got := e.raw(t, http.MethodGet, page, tok, "", nil); got.Code != http.StatusNotFound || got.Body.String() != missingPage.Body.String() {
			t.Errorf("%s search page route = %d %q, want %d %q", name, got.Code, got.Body.String(), missingPage.Code, missingPage.Body.String())
		}
	}
}

func numberedLines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func hasRow(body string, no int) bool { return strings.Contains(body, fmt.Sprintf(`id="L%d"`, no)) }

func TestWorkflowLogWindow_RendersOnlyTheRequestedLines(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, numberedLines(2000)), http.StatusOK)
	win := fmt.Sprintf("%s/jobs/%d/log-window", e.base(), e.spec.JobID)

	rr := e.raw(t, http.MethodGet, win+"?start=2&end=4", e.r.owner.token, "", nil)
	wantCode(t, rr, http.StatusOK)
	body := rr.Body.String()
	if !hasRow(body, 3) || !hasRow(body, 4) || hasRow(body, 2) || hasRow(body, 5) {
		t.Errorf("start=2&end=4 should hold lines 3 and 4 only: %s", body)
	}
	if !strings.Contains(body, "Showing lines 3–4 of 2,000") {
		t.Errorf("window note missing: %s", body)
	}
	if !strings.Contains(body, `id="job-log"`) {
		t.Errorf("the fragment must carry the #job-log container the page swaps")
	}

	body = e.raw(t, http.MethodGet, win+"?around=1500", e.r.owner.token, "", nil).Body.String()
	if !hasRow(body, 1500) || !hasRow(body, 1000) || !hasRow(body, 1999) || hasRow(body, 999) || hasRow(body, 2000) {
		t.Errorf("around=1500 should hold lines 1000–1999")
	}
}

func TestWorkflowLogWindow_NeverRendersMoreThanTheCap(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, numberedLines(7000)), http.StatusOK)
	win := fmt.Sprintf("%s/jobs/%d/log-window", e.base(), e.spec.JobID)

	// Loading later from a window that already holds 5,000 lines drops the earliest lines to stay at the cap.
	body := e.raw(t, http.MethodGet, win+"?start=0&end=6000&dir=after", e.r.owner.token, "", nil).Body.String()
	if hasRow(body, 1000) || !hasRow(body, 1001) || !hasRow(body, 6000) || hasRow(body, 6001) {
		t.Errorf("dir=after should keep the last 5,000 lines of 1–6000")
	}
	body = e.raw(t, http.MethodGet, win+"?start=1000&end=7000&dir=before", e.r.owner.token, "", nil).Body.String()
	if !hasRow(body, 1001) || !hasRow(body, 6000) || hasRow(body, 6001) {
		t.Errorf("dir=before should keep the first 5,000 lines of 1001–7000")
	}
}

func TestWorkflowLogWindow_RefusalsAndNonReaders(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "x\n"), http.StatusOK)
	win := fmt.Sprintf("%s/jobs/%d/log-window", e.base(), e.spec.JobID)
	for _, q := range []string{"?start=-1&end=2", "?start=x&end=2", "?start=5&end=2", "?around=0", "?around=x", "?start=0&end=2&dir=sideways"} {
		wantCode(t, e.raw(t, http.MethodGet, win+q, e.r.owner.token, "", nil), http.StatusBadRequest)
	}

	testutil.Exec(t, e.db, `UPDATE repositories SET private = true WHERE id = $1`, e.r.id)
	stranger := seedSignedInUser(t, e.db)
	for name, tok := range map[string]string{"signed out": "", "stranger": stranger.token} {
		want := e.raw(t, http.MethodGet, fmt.Sprintf("/%s/nosuchrepo/actions/runs/1/jobs/1/log-window?start=0&end=1", e.r.owner.name), tok, "", nil)
		got := e.raw(t, http.MethodGet, win+"?start=0&end=1", tok, "", nil)
		if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
			t.Errorf("%s = %d %q, want a missing repo's %d %q", name, got.Code, got.Body.String(), want.Code, want.Body.String())
		}
	}
}

func TestWorkflowLogWindow_EveryLineShowsTheTimeItsChunkArrived(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "a\nb\n"), http.StatusOK)
	wantCode(t, e.postLog(t, e.spec.Token, 1, 0, "c\n"), http.StatusOK)
	t0 := time.Date(2026, 12, 15, 14, 2, 7, 0, time.UTC)
	t1 := t0.Add(31 * time.Second)
	for seq, at := range map[int]time.Time{0: t0, 1: t1} {
		testutil.Exec(t, e.db, `UPDATE workflow_log_chunks SET created_at = $1 WHERE job_id = $2 AND seq = $3`, at, e.spec.JobID, seq)
	}

	body := e.raw(t, http.MethodGet, fmt.Sprintf("%s/jobs/%d/log-window?start=0&end=3", e.base(), e.spec.JobID), e.r.owner.token, "", nil).Body.String()
	for _, at := range []time.Time{t0, t1} {
		if want := at.Local().Format("15:04:05"); strings.Count(body, ">"+want+"<") < 1 {
			t.Errorf("fragment lacks the time %s: %s", want, body)
		}
	}
	if got := strings.Count(body, "text-muted-foreground/40"); got != 1 {
		t.Errorf("%d dimmed times, want 1 (line b repeats line a's time)", got)
	}

	rr := e.raw(t, http.MethodGet, fmt.Sprintf("%s/jobs/%d/logs", e.apiBase(), e.spec.JobID), e.r.owner.token, "", nil)
	api := decodeBody[struct {
		Times []time.Time `json:"times"`
	}](t, rr)
	if len(api.Times) != 3 || !api.Times[0].Equal(t0) || !api.Times[2].Equal(t1) {
		t.Errorf("api times = %v, want [t0 t0 t1]", api.Times)
	}
}

func TestWorkflowLogSearch_BothRoutesShareOnePerMinuteBudget(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "x\n"), http.StatusOK)
	api := fmt.Sprintf("%s/jobs/%d/logs/search?q=x", e.apiBase(), e.spec.JobID)
	page := fmt.Sprintf("%s/jobs/%d/log-search?q=x", e.base(), e.spec.JobID)
	for i := range 60 {
		path := api
		if i%2 == 1 {
			path = page
		}
		wantCode(t, e.raw(t, http.MethodGet, path, e.r.owner.token, "", nil), http.StatusOK)
	}
	wantCode(t, e.raw(t, http.MethodGet, api, e.r.owner.token, "", nil), http.StatusTooManyRequests)
	wantCode(t, e.raw(t, http.MethodGet, page, e.r.owner.token, "", nil), http.StatusTooManyRequests)
}

func TestWorkflowLogSearch_OnlyAFinishedJobsAnswerIsCacheable(t *testing.T) {
	e := newLogAPIEnv(t)
	wantCode(t, e.postLog(t, e.spec.Token, 0, 0, "x\n"), http.StatusOK)
	paths := []string{
		fmt.Sprintf("%s/jobs/%d/logs/search?q=x", e.apiBase(), e.spec.JobID),
		fmt.Sprintf("%s/jobs/%d/log-search?q=x", e.base(), e.spec.JobID),
	}
	for _, p := range paths {
		if cc := e.raw(t, http.MethodGet, p, e.r.owner.token, "", nil).Header().Get("Cache-Control"); cc != "private, no-store" {
			t.Errorf("running job, GET %s: Cache-Control = %q, want private, no-store", p, cc)
		}
	}
	if err := e.svcs.WorkflowRun.FinishJob(context.Background(), e.spec.JobID, "success", ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		rr := e.raw(t, http.MethodGet, p, e.r.owner.token, "", nil)
		if cc := rr.Header().Get("Cache-Control"); cc != "private, max-age=60" || !strings.Contains(rr.Header().Get("Vary"), "Cookie") {
			t.Errorf("finished job, GET %s: Cache-Control = %q Vary = %q, want private, max-age=60 varying on credentials", p, cc, rr.Header().Get("Vary"))
		}
	}
}
