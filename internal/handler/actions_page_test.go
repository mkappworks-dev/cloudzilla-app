package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type actionsEnv struct {
	*runnerEnv
	writer, reader signedInUser
}

func newActionsEnv(t *testing.T) *actionsEnv {
	t.Helper()
	e := &actionsEnv{runnerEnv: newRunnerEnvWith(t, withSecretKey)}
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.svcs.WithStorage(backend)
	e.writer, e.reader = seedSignedInUser(t, e.db), seedSignedInUser(t, e.db)
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, e.writer.id, e.r.id)
	return e
}

func (e *actionsEnv) base() string { return e.r.path + "/actions" }

func (e *actionsEnv) req(method, path, token string, form url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	return rr
}

func (e *actionsEnv) get(t *testing.T, path, token string, want int) string {
	t.Helper()
	rr := e.req(http.MethodGet, path, token, nil)
	if rr.Code != want {
		t.Fatalf("GET %s = %d, want %d: %.300s", path, rr.Code, want, rr.Body.String())
	}
	return rr.Body.String()
}

func mustContain(t *testing.T, page string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(page, w) {
			t.Errorf("page is missing %q", w)
		}
	}
}

func mustNotContain(t *testing.T, page string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(page, w) {
			t.Errorf("page should not contain %q", w)
		}
	}
}

func TestActionsList_ShowsRunsAndTheTabToAReader(t *testing.T) {
	e := newActionsEnv(t)
	page := e.get(t, e.base(), e.reader.token, http.StatusOK)
	mustContain(t, page, "add ci", "CI", `href="`+e.base()+`/runs/1"`, "Queued", `href="`+e.base()+`"`, "Commit statuses")
	mustNotContain(t, page, "Run a workflow by hand")
}

func TestActionsList_FiltersByStatusAndSaysWhenNothingMatches(t *testing.T) {
	e := newActionsEnv(t)
	mustContain(t, e.get(t, e.base()+"?status=queued", e.reader.token, http.StatusOK), `/runs/1"`)
	page := e.get(t, e.base()+"?status=success", e.reader.token, http.StatusOK)
	mustContain(t, page, "No runs match these filters.", "status Succeeded")
	mustNotContain(t, page, `/runs/1"`)
	mustNotContain(t, e.get(t, e.base()+"?status=%3Cscript%3E", e.reader.token, http.StatusOK), "<script>alert")
}

func TestActionsList_EmptyRepoExplainsWorkflowsAndExternalStatuses(t *testing.T) {
	e := newCIPushEnv(t)
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	page := a.get(t, e.r.path+"/actions", e.r.owner.token, http.StatusOK)
	mustContain(t, page, "No workflows in this repository yet", ".cloudzilla/workflows/", "Commit statuses",
		`href="`+e.r.path+`/new/main/.cloudzilla/workflows?filename=ci.yml"`, "Copy the example workflow")
	mustNotContain(t, page, "Run a workflow by hand", `aria-label="Filter runs"`)
	// A filter in the address still shows the filters, so it can be cleared.
	mustContain(t, a.get(t, e.r.path+"/actions?status=failure", e.r.owner.token, http.StatusOK), `aria-label="Filter runs"`)
}

func TestActionsList_WorkflowWithNoRunsSaysNoRunsYet(t *testing.T) {
	e := newActionsEnv(t)
	testutil.Exec(t, e.db, `DELETE FROM workflow_runs WHERE repo_id = $1`, e.r.id)
	page := e.get(t, e.base(), e.writer.token, http.StatusOK)
	mustContain(t, page, "No runs yet", "Run a workflow by hand")
	mustNotContain(t, page, "No workflows in this repository yet", "Add a workflow", `aria-label="Filter runs"`)
}

func TestActionsList_RepoWithRunsKeepsFiltersAndRunWorkflow(t *testing.T) {
	e := newActionsEnv(t)
	page := e.get(t, e.base(), e.writer.token, http.StatusOK)
	mustContain(t, page, "Run a workflow by hand", `aria-label="Filter runs"`)
}

func TestActionsList_NoCommitStatusesShowsTheCommandWithCopy(t *testing.T) {
	e := newCIPushEnv(t)
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	page := a.get(t, e.r.path+"/actions?source=statuses", e.r.owner.token, http.StatusOK)
	mustContain(t, page, "No commit statuses reported yet.", `id="status-command"`, `aria-label="Copy the command"`)
}

func TestActionsList_CommitStatusesFilterListsExternalCI(t *testing.T) {
	e := newActionsEnv(t)
	repo, _ := e.svcs.Repo.GetByID(context.Background(), e.r.id)
	cs := &model.CommitStatus{RepoID: e.r.id, SHA: e.sha, Context: "buildkite/linux", State: model.CommitStatusSuccess,
		Description: "Build 7 passed", CreatorID: e.r.owner.id}
	if err := e.svcs.CommitStatus.Upsert(context.Background(), service.FullView(repo), e.sha, cs); err != nil {
		t.Fatal(err)
	}
	page := e.get(t, e.base()+"?source=statuses", e.reader.token, http.StatusOK)
	mustContain(t, page, "buildkite/linux", "Build 7 passed")
}

func TestChecks_RedirectsToActions(t *testing.T) {
	e := newActionsEnv(t)
	rr := e.req(http.MethodGet, e.r.path+"/checks?source=statuses", e.reader.token, nil)
	if rr.Code != http.StatusMovedPermanently || rr.Header().Get("Location") != e.base()+"?source=statuses" {
		t.Fatalf("got %d %q", rr.Code, rr.Header().Get("Location"))
	}
}

func TestActionsTab_IsHiddenWhenRepoCIIsOffUnlessItHasRuns(t *testing.T) {
	e := newCIPushEnv(t)
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	if err := e.svcs.WorkflowRun.SetRepoEnabled(context.Background(), e.r.id, false); err != nil {
		t.Fatal(err)
	}
	mustNotContain(t, a.get(t, e.r.path, e.r.owner.token, http.StatusOK), `href="`+e.r.path+`/actions"`)

	n := newActionsEnv(t)
	if err := n.svcs.WorkflowRun.SetRepoEnabled(context.Background(), n.r.id, false); err != nil {
		t.Fatal(err)
	}
	mustContain(t, n.get(t, n.r.path, n.r.owner.token, http.StatusOK), `href="`+n.r.path+`/actions"`)
}

func TestActionsRun_PageShowsGraphJobsAndQueuedNoRunnerState(t *testing.T) {
	e := newActionsEnv(t)
	page := e.get(t, e.base()+"/runs/1", e.reader.token, http.StatusOK)
	mustContain(t, page, "Job graph", ">test<", ">build<", "No runner with label "+e.label, "Reported as", "Attempt")
	mustContain(t, page, `Commit status <span class="font-mono break-all">ci/test</span>`)
	mustNotContain(t, page, "ci/&lt;job&gt;")
	mustNotContain(t, page, "Cancel run", "Re-run")

	writer := e.get(t, e.base()+"/runs/1", e.writer.token, http.StatusOK)
	mustContain(t, writer, "Cancel run", e.base()+"/runs/1/cancel")
	e.get(t, e.base()+"/runs/99", e.reader.token, http.StatusNotFound)
}

func TestActionsRun_QueuedJobThatNeedsANewerRunnerSaysSo(t *testing.T) {
	e := newActionsEnv(t)
	token := e.registerRunner(t, nil)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET runner_protocol = 1 WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)
	if spec := e.claim(t, token); spec != nil {
		t.Fatalf("an old runner claimed %+v", spec)
	}
	page := e.get(t, e.base()+"/runs/1", e.writer.token, http.StatusOK)
	mustContain(t, page, "Needs a newer cz-runner", "This job needs a newer cz-runner", "runs-on: "+e.label, e.r.path+"/settings#runners")
	mustNotContain(t, page, "No runner with label", "Waiting for a runner")
	mustContain(t, e.get(t, e.base(), e.reader.token, http.StatusOK), "Needs a newer cz-runner")

	testutil.Exec(t, e.db, `UPDATE ci_runners SET protocol = 1 WHERE labels ? $1`, e.label)
	page = e.get(t, e.base()+"/runs/1", e.reader.token, http.StatusOK)
	mustContain(t, page, "Waiting for a runner")
	mustNotContain(t, page, "newer cz-runner")
}

func TestActionsRun_LinesBeforeTheFirstStepComeFirst(t *testing.T) {
	e := newActionsEnv(t)
	spec := e.claim(t, e.registerRunner(t, nil))
	le := &logAPIEnv{runnerEnv: e.runnerEnv, spec: spec, run: spec.RunNumber}
	wantCode(t, le.postLog(t, spec.Token, 0, -1, "Workflow token permissions: none\n"), http.StatusOK)
	wantCode(t, le.postLog(t, spec.Token, 1, 0, "from the step\n"), http.StatusOK)
	wantCode(t, le.postLog(t, spec.Token, 2, -1, "from a service\n"), http.StatusOK)
	page := e.get(t, e.base()+"/runs/1?job="+fmt.Sprint(spec.JobID), e.reader.token, http.StatusOK)
	last := -1
	for _, want := range []string{"Set up job", "Workflow token permissions: none", "from the step", "Job output", "from a service"} {
		at := strings.Index(page, want)
		if at <= last {
			t.Errorf("%q is at %d, after %d expected", want, at, last)
		}
		last = at
	}
}

func TestActionsRun_RunningJobTailsByOffsetAndStopsWhenItEnds(t *testing.T) {
	e := newActionsEnv(t)
	spec := e.claim(t, e.registerRunner(t, nil))
	le := &logAPIEnv{runnerEnv: e.runnerEnv, spec: spec, run: spec.RunNumber}
	wantCode(t, le.postLog(t, spec.Token, 0, 0, "alpha\n\x1b[32mgreen\x1b[0m\n"), http.StatusOK)

	page := e.get(t, e.base()+"/runs/1?job="+fmt.Sprint(spec.JobID), e.reader.token, http.StatusOK)
	mustContain(t, page, `id="L1"`, `id="L2"`, "alpha", `class="text-success"`, "Live", `hx-trigger="every 2s"`,
		fmt.Sprintf("jobs/%d/tail?offset=2", spec.JobID))

	wantCode(t, le.postLog(t, spec.Token, 1, 0, "beta\n"), http.StatusOK)
	tail := e.get(t, fmt.Sprintf("%s/runs/1/jobs/%d/tail?offset=2", e.base(), spec.JobID), e.reader.token, http.StatusOK)
	mustContain(t, tail, `hx-swap-oob="beforeend:#step-0-log"`, `id="L3"`, "beta", "tail?offset=3", `hx-trigger="every 2s"`)
	mustNotContain(t, tail, "alpha")

	if err := e.svcs.WorkflowRun.FinishJob(context.Background(), spec.JobID, "success", ""); err != nil {
		t.Fatal(err)
	}
	done := e.req(http.MethodGet, fmt.Sprintf("%s/runs/1/jobs/%d/tail?offset=3", e.base(), spec.JobID), e.reader.token, nil)
	if done.Header().Get("HX-Refresh") != "true" || strings.Contains(done.Body.String(), "hx-trigger") {
		t.Errorf("a finished job's tail should refresh the page and stop polling: %v %q", done.Header(), done.Body.String())
	}
}

func TestActionsRun_ControlsNeedWriteAndHideBehindTheSameNotFound(t *testing.T) {
	e := newActionsEnv(t)
	cancel := e.base() + "/runs/1/cancel"
	if rr := e.req(http.MethodPost, cancel, "", nil); rr.Code != http.StatusUnauthorized && rr.Code != http.StatusForbidden {
		t.Errorf("signed-out cancel = %d", rr.Code)
	}
	if rr := e.req(http.MethodPost, cancel, e.reader.token, nil); rr.Code != http.StatusForbidden {
		t.Errorf("reader cancel = %d", rr.Code)
	}
	for _, path := range []string{"/runs/1/rerun", "/runs/1/approve", "/dispatch"} {
		if rr := e.req(http.MethodPost, e.base()+path, e.reader.token, url.Values{"workflow": {"ci.yml"}, "ref": {"main"}}); rr.Code != http.StatusForbidden {
			t.Errorf("reader POST %s = %d", path, rr.Code)
		}
	}

	rr := e.req(http.MethodPost, cancel, e.writer.token, nil)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != e.base()+"/runs/1" {
		t.Fatalf("writer cancel = %d %q", rr.Code, rr.Header().Get("Location"))
	}
	page := e.get(t, e.base()+"/runs/1", e.reader.token, http.StatusOK)
	mustContain(t, page, "Cancelled by "+e.writer.name)
	rr = e.req(http.MethodPost, cancel, e.writer.token, nil)
	if loc := rr.Header().Get("Location"); loc != e.base()+"/runs/1?err=finished" {
		t.Errorf("second cancel went to %q", loc)
	}
	mustContain(t, e.get(t, e.base()+"/runs/1?err=finished", e.writer.token, http.StatusOK), "That run has already finished.")
	mustNotContain(t, e.get(t, e.base()+"/runs/1?err=%3Cb%3Ex", e.writer.token, http.StatusOK), "<b>x")
}

func TestActionsRun_RerunFailedRunsOnlyTheFailedJob(t *testing.T) {
	e := newActionsEnv(t)
	tok := e.registerRunner(t, nil)
	spec := e.claim(t, tok)
	wantCode(t, e.call(t, http.MethodPost, fmt.Sprintf("/api/runner/jobs/%d/finish", spec.JobID), tok, map[string]string{"result": "failure", "message": "boom"}), http.StatusNoContent)

	page := e.get(t, e.base()+"/runs/1", e.writer.token, http.StatusOK)
	mustContain(t, page, "Re-run failed jobs", "Re-run all jobs", `name="failed" value="1"`)
	if rr := e.req(http.MethodPost, e.base()+"/runs/1/rerun", e.writer.token, url.Values{"failed": {"1"}}); rr.Code != http.StatusSeeOther || strings.Contains(rr.Header().Get("Location"), "err=") {
		t.Fatalf("rerun = %d %q", rr.Code, rr.Header().Get("Location"))
	}
	run, _ := e.svcs.WorkflowRun.GetRun(context.Background(), service.FullView(&model.Repository{ID: e.r.id}), 1)
	if run.Attempt != 2 {
		t.Errorf("attempt = %d", run.Attempt)
	}
}

func TestActionsRun_CancelledJobNamesTheButtonThatRerunsIt(t *testing.T) {
	e := newActionsEnv(t)
	tok := e.registerRunner(t, nil)
	e.claim(t, tok)
	if rr := e.req(http.MethodPost, e.base()+"/runs/1/cancel", e.writer.token, nil); rr.Code != http.StatusSeeOther {
		t.Fatalf("cancel = %d", rr.Code)
	}

	page := e.get(t, e.base()+"/runs/1", e.writer.token, http.StatusOK)
	mustContain(t, page, "Re-run cancelled jobs", `name="failed" value="1"`, "Use “Re-run cancelled jobs” to capture its log")
	mustNotContain(t, page, "Re-run failed jobs", "Re-run the job to capture its log")
}

func TestActionsDispatch_WriterPicksAWorkflowAndRef(t *testing.T) {
	e := newCIPushEnv(t)
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	writer := seedSignedInUser(t, e.db)
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, writer.id, e.r.id)
	wf := "name: Manual\non: workflow_dispatch\njobs:\n  go:\n    runs-on: x\n    steps:\n      - run: echo hi\n"
	c := testutil.NewPushClient(t, e.r.git)
	sha := c.Commit(e.r.mainTip, map[string]string{".cloudzilla/workflows/manual.yml": wf}, "add manual")
	e.push(t, c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: sha})

	page := a.get(t, e.r.path+"/actions", writer.token, http.StatusOK)
	mustContain(t, page, "Run a workflow by hand", `value="manual.yml"`, `value="main"`, "workflow_dispatch")
	mustNotContain(t, a.get(t, e.r.path+"/actions", seedSignedInUser(t, e.db).token, http.StatusOK), "Run a workflow by hand")

	rr := a.req(http.MethodPost, e.r.path+"/actions/dispatch", writer.token, url.Values{"workflow": {"manual.yml"}, "ref": {"main"}})
	if rr.Code != http.StatusSeeOther || !strings.HasPrefix(rr.Header().Get("Location"), e.r.path+"/actions/runs/") || strings.Contains(rr.Header().Get("Location"), "err=") {
		t.Fatalf("dispatch = %d %q", rr.Code, rr.Header().Get("Location"))
	}
	if rr := a.req(http.MethodPost, e.r.path+"/actions/dispatch", writer.token, url.Values{"workflow": {"../x.yml"}, "ref": {"main"}}); !strings.Contains(rr.Header().Get("Location"), "err=") {
		t.Errorf("a path-like workflow name was accepted: %q", rr.Header().Get("Location"))
	}
}

func TestActionsRun_ForkRunWaitsForApprovalAndOnlyAWriterSeesTheButton(t *testing.T) {
	e := newActionsEnv(t)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'waiting', no_secrets = true WHERE repo_id = $1`, e.r.id)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'waiting' WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)

	reader := e.get(t, e.base()+"/runs/1", e.reader.token, http.StatusOK)
	mustContain(t, reader, "Approval required", "A writer has to approve it")
	mustNotContain(t, reader, "Approve and run", "data-dialog=")
	writer := e.get(t, e.base()+"/runs/1", e.writer.token, http.StatusOK)
	mustContain(t, writer, "Approve and run", e.base()+"/runs/1/approve", "It gets no secrets", `data-dialog="approve-run-dialog"`, `<dialog id="approve-run-dialog"`)
	mustContain(t, e.get(t, e.base(), e.writer.token, http.StatusOK), ">Approve</button>")
	mustNotContain(t, e.get(t, e.base(), e.reader.token, http.StatusOK), ">Approve</button>")

	if rr := e.req(http.MethodPost, e.base()+"/runs/1/approve", e.writer.token, nil); strings.Contains(rr.Header().Get("Location"), "err=") {
		t.Fatalf("approve: %q", rr.Header().Get("Location"))
	}
	if run, _ := e.svcs.WorkflowRun.GetRun(context.Background(), service.FullView(&model.Repository{ID: e.r.id}), 1); run.Status != model.CIStatusQueued || !run.NoSecrets {
		t.Errorf("run after approve = %+v", run)
	}
}

func TestActionsRun_YAMLErrorShowsTheFileWithTheMessageUnderItsLine(t *testing.T) {
	e := newCIPushEnv(t)
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	bad := "name: Deploy\non: push\njobs:\n  d:\n    runs-on: x\n    steps:\n      - with: {a: b}\n"
	c := testutil.NewPushClient(t, e.r.git)
	sha := c.Commit(e.r.mainTip, map[string]string{".cloudzilla/workflows/deploy.yml": bad}, "bad")
	e.push(t, c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: sha})

	page := a.get(t, e.r.path+"/actions/runs/1", e.r.owner.token, http.StatusOK)
	mustContain(t, page, "Invalid workflow file", "No jobs ran.", "with: {a: b}", "Invalid workflow")
	list := a.get(t, e.r.path+"/actions", e.r.owner.token, http.StatusOK)
	mustContain(t, list, "deploy.yml couldn't be parsed on main", "Invalid workflow")
}

func TestActionsRun_PrivateRepoLooksMissingToAStranger(t *testing.T) {
	e := newActionsEnv(t)
	testutil.Exec(t, e.db, `UPDATE repositories SET private = true WHERE id = $1`, e.r.id)
	stranger := seedSignedInUser(t, e.db)
	for _, p := range []string{e.base(), e.base() + "/runs/1", e.base() + "/runs/1/jobs/1/tail"} {
		e.get(t, p, stranger.token, http.StatusNotFound)
		e.get(t, p, "", http.StatusNotFound)
	}
	missing := e.get(t, "/nobody/nothing/actions", stranger.token, http.StatusNotFound)
	private := e.get(t, e.base(), stranger.token, http.StatusNotFound)
	if strings.Contains(private, e.r.name) || len(private) != len(missing) && !strings.Contains(private, "Page not found") {
		t.Errorf("a private repo's 404 differs from a missing repo's")
	}
	if rr := e.req(http.MethodPost, e.base()+"/runs/1/cancel", stranger.token, nil); rr.Code != http.StatusNotFound {
		t.Errorf("stranger cancel = %d", rr.Code)
	}
}

func failedJobPage(t *testing.T, e *actionsEnv, step0, step1, result string) string {
	t.Helper()
	runnerTok := e.registerRunner(t, nil)
	spec := e.claim(t, runnerTok)
	le := &logAPIEnv{runnerEnv: e.runnerEnv, spec: spec, run: spec.RunNumber}
	for pos, text := range []string{step0, step1} {
		status := "success"
		if pos == 1 && result == "failure" {
			status = "failure"
		}
		path := jobPath(spec.JobID, fmt.Sprintf("steps/%d", pos))
		wantCode(t, e.call(t, http.MethodPost, path, runnerTok, runnerapi.StepRequest{Status: "running"}), http.StatusNoContent)
		wantCode(t, le.postLog(t, spec.Token, pos, pos, text), http.StatusOK)
		wantCode(t, e.call(t, http.MethodPost, path, runnerTok, runnerapi.StepRequest{Status: status}), http.StatusNoContent)
	}
	wantCode(t, e.call(t, http.MethodPost, jobPath(spec.JobID, "finish"), runnerTok, runnerapi.FinishRequest{Result: result}), http.StatusNoContent)
	return e.get(t, e.base()+"/runs/1?job="+fmt.Sprint(spec.JobID), e.reader.token, http.StatusOK)
}

func TestActionsRun_FailedJobOffersAJumpToTheFirstMarkedLineOfItsFirstFailedStep(t *testing.T) {
	e := newActionsEnv(t)
	page := failedJobPage(t, e, "ok\nFAIL early noise in a passing step\n", "start\n--- FAIL: TestX\nlater\nERROR again\n", "failure")
	mustContain(t, page, `data-failure-line="4"`, "Jump to failure", "Expand all", "Collapse all", "/log-search", "Match case", `role="menuitemcheckbox" aria-checked="false" data-ts-toggle`)
}

func TestActionsRun_JumpFallsBackToTheFailedStepsLastLine(t *testing.T) {
	e := newActionsEnv(t)
	page := failedJobPage(t, e, "ok\n", "a\nb\nc\n", "failure")
	mustContain(t, page, `data-failure-line="4"`)
}

func TestActionsRun_JumpReachesAFailurePastTheFirstWindow(t *testing.T) {
	e := newActionsEnv(t)
	var step1 strings.Builder
	for i := 1; i <= 6000; i++ {
		if i == 5400 {
			step1.WriteString("FAIL: deep in the log\n")
			continue
		}
		fmt.Fprintf(&step1, "line %d\n", i)
	}
	page := failedJobPage(t, e, "one\n", step1.String(), "failure")
	mustContain(t, page, `data-failure-line="5401"`)
	mustNotContain(t, page, `id="L5401"`)
}

func TestActionsRun_SucceededJobHasNoJumpButKeepsExpandAndCollapse(t *testing.T) {
	e := newActionsEnv(t)
	page := failedJobPage(t, e, "ok\n", "fine\n", "success")
	mustNotContain(t, page, "Jump to failure", "data-failure-line")
	mustContain(t, page, "Expand all", "Collapse all")
}

func TestActionsList_FinishedRunShowsWhenItStarted(t *testing.T) {
	e := newActionsEnv(t)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'success', created_at = '2020-01-01', started_at = '2020-02-02', finished_at = '2020-03-03' WHERE repo_id = $1`, e.r.id)
	page := e.get(t, e.base(), e.reader.token, http.StatusOK)
	mustContain(t, page, `<span class="sr-only">Started </span>`, "Feb 2, 2020")
	mustNotContain(t, page, "Mar 3, 2020")
}

const inputsWorkflow = `name: Release
on:
  workflow_dispatch:
    inputs:
      version:
        description: Version to release
        required: true
      target:
        type: choice
        options: [staging, production]
        default: staging
      dry_run:
        type: boolean
        default: True
      count:
        type: number
        default: +16
jobs:
  go:
    runs-on: x
    steps:
      - run: echo hi
`

func newDispatchEnv(t *testing.T) *actionsEnv {
	t.Helper()
	e := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: newCIPushEnv(t)}}
	e.writer, e.reader = seedSignedInUser(t, e.db), seedSignedInUser(t, e.db)
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, e.writer.id, e.r.id)
	jobs := "\njobs:\n  go:\n    runs-on: x\n    steps:\n      - run: echo hi\n"
	c := testutil.NewPushClient(t, e.r.git)
	sha := c.Commit(e.r.mainTip, map[string]string{
		".cloudzilla/workflows/release.yml": inputsWorkflow,
		".cloudzilla/workflows/plain.yml":   "on: workflow_dispatch" + jobs,
		".cloudzilla/workflows/ci.yml":      "on: push" + jobs,
	}, "add release")
	e.push(t, c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: sha})
	return e
}

func (e *actionsEnv) dispatch(form url.Values) *httptest.ResponseRecorder {
	return e.req(http.MethodPost, e.base()+"/dispatch", e.writer.token, form)
}

func TestActionsDispatch_FieldsPerInputType(t *testing.T) {
	e := newDispatchEnv(t)
	fields := e.base() + "/dispatch/fields?ref=main&workflow="

	mustContain(t, e.get(t, fields+"release.yml", e.writer.token, http.StatusOK),
		`name="inputs_for" value="release.yml@main"`, "Version to release",
		`aria-describedby="dispatch-input-version-hint"`, `name="inputs.version"`, `name="inputs.target"`,
		`<option value="staging" selected>`, `type="hidden" name="inputs.dry_run" value="false"`, " checked", `type="number"`, `value="16"`)
	mustNotContain(t, e.get(t, fields+"plain.yml", e.writer.token, http.StatusOK), `name="inputs.`)
	mustContain(t, e.get(t, fields+"ci.yml", e.writer.token, http.StatusOK), "has no workflow_dispatch trigger")
	mustContain(t, e.get(t, e.base()+"/dispatch/fields?ref=gone&workflow=release.yml", e.writer.token, http.StatusOK), "does not exist")
	e.get(t, fields+"release.yml", e.reader.token, http.StatusForbidden)
}

func TestActionsDispatch_InvalidInputsReopenTheFormWithTheErrors(t *testing.T) {
	e := newDispatchEnv(t)
	rr := e.dispatch(url.Values{"workflow": {"release.yml"}, "ref": {"main"}, "inputs_for": {"release.yml@main"},
		"inputs.version": {""}, "inputs.target": {"moon"}, "inputs.dry_run": {"false"}, "inputs.count": {"many"}, "inputs.gone": {"x"}})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rr.Code)
	}
	page := rr.Body.String()
	mustContain(t, page, `<details class="relative" open`, `id="dispatch-input-version-error"`, "version is required",
		"target must be one of: staging, production", "count must be a number", `value="many"`, "gone is not an input of this workflow",
		`<option value="release.yml" selected>`)
	mustNotContain(t, page, " checked")
}

func TestActionsDispatch_CheckboxAndRunPageInputs(t *testing.T) {
	e := newDispatchEnv(t)
	rr := e.dispatch(url.Values{"workflow": {"release.yml"}, "ref": {"main"}, "inputs_for": {"release.yml@main"},
		"inputs.version": {"v9.8.7"}, "inputs.target": {"production"}, "inputs.dry_run": {"false", "true"}, "inputs.count": {""}})
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rr.Code)
	}
	page := e.get(t, rr.Header().Get("Location"), e.reader.token, http.StatusOK)
	mustContain(t, page, ">Inputs</dt>", "v9.8.7", "production", ">dry_run</span>", ">true</span>", "No value")
}

// Without JavaScript the fields stay those of the Workflow the page opened with.
func TestActionsDispatch_FieldsOfAnotherWorkflowDoNotStartARun(t *testing.T) {
	e := newDispatchEnv(t)
	stale := url.Values{"workflow": {"release.yml"}, "ref": {"main"}, "inputs_for": {"plain.yml@main"}}
	rr := e.dispatch(stale)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rr.Code)
	}
	mustContain(t, rr.Body.String(), "Check the inputs of release.yml at main, then run it.", `name="inputs.version"`)

	rr = e.dispatch(url.Values{"workflow": {"plain.yml"}, "ref": {"main"}, "inputs_for": {"release.yml@main"}, "inputs.version": {"v1"}})
	if rr.Code != http.StatusSeeOther || strings.Contains(rr.Header().Get("Location"), "err=") {
		t.Errorf("a workflow without inputs = %d %q, want a run", rr.Code, rr.Header().Get("Location"))
	}
}

func TestActionsList_ScheduleFilterAndWording(t *testing.T) {
	e := newActionsEnv(t)
	mustContain(t, e.get(t, e.base()+"?event=schedule", e.reader.token, http.StatusOK), "No runs match these filters.")
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET event = 'schedule', trigger_user_id = NULL WHERE repo_id = $1`, e.r.id)
	page := e.get(t, e.base()+"?event=schedule", e.reader.token, http.StatusOK)
	mustContain(t, page, `/runs/1"`, "<span>Scheduled</span>", `<option value="schedule" selected>`)
}

func TestActionsList_AMergeQueueRunNamesItsPullRequestAndBaseBranch(t *testing.T) {
	e := newActionsEnv(t)
	pull := seedOpenPull(t, e.db, seededRepo{id: e.r.id, owner: e.r.owner})
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET event = 'merge_group', ref = 'refs/queue/7', pull_request_id = $2 WHERE repo_id = $1`, e.r.id, pull)
	for _, path := range []string{e.base() + "?event=merge_group", e.base() + "/runs/1"} {
		page := e.get(t, path, e.reader.token, http.StatusOK)
		mustContain(t, page, "Merge queue for", "/pulls/1", ">main<")
		mustNotContain(t, page, "refs/queue/7")
	}
	mustContain(t, e.get(t, e.base()+"?event=push", e.reader.token, http.StatusOK), "No runs match these filters.")
}
