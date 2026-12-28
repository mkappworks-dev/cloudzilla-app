package handler_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var pollURL = regexp.MustCompile(`id="run-poll" hidden hx-get="([^"]+)" hx-trigger="every 2s"`)

const (
	panelSwap = `id="run-job" hx-swap-oob="innerHTML"`
	headSwap  = `id="job-head" hx-swap-oob="innerMorph"`
)

func nextPoll(t *testing.T, body string) string {
	t.Helper()
	m := pollURL.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("nothing polls: %.300s", body)
	}
	return html.UnescapeString(m[1])
}

func (e *actionsEnv) unchanged(t *testing.T, poll, token string) {
	t.Helper()
	if rr := e.req(http.MethodGet, poll, token, nil); rr.Code != http.StatusNoContent || rr.Body.Len() != 0 {
		t.Errorf("poll of an unchanged run = %d %.200s", rr.Code, rr.Body.String())
	}
}

func TestActionsRunPoll_AQueuedJobStartsWithoutAReload(t *testing.T) {
	e := newActionsEnv(t)
	run := e.base() + "/runs/1"
	page := e.get(t, run, e.reader.token, http.StatusOK)
	mustContain(t, page, "No runner with label")
	poll := nextPoll(t, page)
	e.unchanged(t, poll, e.reader.token)

	runner := e.registerRunner(t, nil)
	testutil.Exec(t, e.db, `UPDATE ci_runners SET last_contact_at = NOW() WHERE labels ? $1`, e.label)
	update := e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, panelSwap, "Waiting for a runner.", "The page updates when it starts.")
	poll = nextPoll(t, update)
	e.unchanged(t, poll, e.reader.token)

	spec := e.claim(t, runner)
	update = e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, panelSwap, fmt.Sprintf("jobs/%d/tail?offset=0", spec.JobID), "Running for", "running for")
	mustNotContain(t, update, "Waiting for a runner", "<html")
	poll = nextPoll(t, update)
	e.unchanged(t, poll, e.reader.token)

	testutil.Exec(t, e.db, `UPDATE workflow_steps SET status = 'running', started_at = NOW() WHERE job_id = $1 AND position = 0`, spec.JobID)
	update = e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, panelSwap, `data-step="0" open`)
	poll = nextPoll(t, update)
	e.unchanged(t, poll, e.reader.token)

	if err := e.svcs.WorkflowRun.FinishJob(context.Background(), spec.JobID, model.CIStatusSuccess, ""); err != nil {
		t.Fatal(err)
	}
	update = e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, headSwap, "Succeeded after")
	mustNotContain(t, update, panelSwap)
	poll = nextPoll(t, update)

	if err := e.svcs.WorkflowRun.Cancel(context.Background(), e.repo(t), 1, e.writer.id); err != nil {
		t.Fatal(err)
	}
	update = e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, "Cancelled by "+e.writer.name, `<div id="run-poll" hidden></div>`)
	mustNotContain(t, update, "hx-trigger")
	mustNotContain(t, e.get(t, run, e.reader.token, http.StatusOK), "?seen=")
}

func TestActionsRunPoll_AJobThatNeedsAnotherStaysSelected(t *testing.T) {
	e := newActionsEnv(t)
	var build int64
	if err := e.db.QueryRow(`SELECT j.id FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id WHERE r.repo_id = $1 AND j.name = 'build'`, e.r.id).Scan(&build); err != nil {
		t.Fatal(err)
	}
	page := e.get(t, fmt.Sprintf("%s/runs/1?job=%d", e.base(), build), e.reader.token, http.StatusOK)
	mustContain(t, page, "Waiting for the jobs it needs")
	poll := nextPoll(t, page)

	spec := e.claim(t, e.registerRunner(t, nil))
	update := e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, headSwap, "Waiting for the jobs it needs")
	mustNotContain(t, update, panelSwap)
	poll = nextPoll(t, update)

	if err := e.svcs.WorkflowRun.FinishJob(context.Background(), spec.JobID, model.CIStatusSuccess, ""); err != nil {
		t.Fatal(err)
	}
	update = e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, panelSwap, "Waiting for a runner")
	if next := nextPoll(t, update); !strings.Contains(next, fmt.Sprintf("job=%d", build)) {
		t.Errorf("the next poll left the job: %s", next)
	}
}

func TestActionsRunPoll_AnApprovalShows(t *testing.T) {
	e := newActionsEnv(t)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'waiting', no_secrets = true WHERE repo_id = $1`, e.r.id)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'waiting' WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)
	run := e.base() + "/runs/1"
	page := e.get(t, run, e.writer.token, http.StatusOK)
	mustContain(t, page, "Approve and run", "Waiting for approval of the run")
	poll := nextPoll(t, page)
	e.unchanged(t, poll, e.writer.token)

	if rr := e.req(http.MethodPost, run+"/approve", e.r.owner.token, url.Values{}); rr.Code != http.StatusSeeOther {
		t.Fatalf("approve = %d", rr.Code)
	}
	update := e.get(t, poll, e.writer.token, http.StatusOK)
	mustContain(t, update, panelSwap, "Queued")
	mustNotContain(t, update, "Approve and run", "Approval required")
}

func TestActionsRunPoll_ADeploymentDecisionShows(t *testing.T) {
	e := newActionsEnv(t)
	run := e.startDeployment(t, model.CIEnvironmentRules{RequireReview: true}, e.reader.name)
	page := e.get(t, run, e.reader.token, http.StatusOK)
	mustContain(t, page, `id="gate-comment:production"`)
	poll := nextPoll(t, page)
	e.unchanged(t, poll, e.reader.token)

	if got := e.decide(run, e.reader.token, "approve"); got != run {
		t.Fatalf("approve = %s", got)
	}
	update := e.get(t, poll, e.reader.token, http.StatusOK)
	mustContain(t, update, panelSwap, "Approved by "+e.reader.name)
	mustNotContain(t, update, "gate-comment")
}
