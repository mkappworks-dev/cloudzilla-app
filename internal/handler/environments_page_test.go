package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// Deploys once and returns the commit.
func (e *claimEnv) deploy(t *testing.T, result, url string) (sha string) {
	t.Helper()
	e.dispatch(t)
	ship := e.claim(t, runnerapi.Protocol)
	e.finish(t, ship, runnerapi.FinishRequest{Result: result, EnvironmentURL: url})
	e.finish(t, e.claim(t, runnerapi.Protocol), runnerapi.FinishRequest{Result: "success"})
	return ship.SHA[:7]
}

func TestEnvironmentPages_TheLiveOneIsTheLastThatSucceeded(t *testing.T) {
	e := newClaimEnv(t)
	list, page := e.base()+"/environments", e.base()+"/environments/production"
	mustContain(t, e.get(t, list, "", http.StatusOK), "Nothing deployed yet")
	mustContain(t, e.get(t, page, "", http.StatusOK), "Nothing deployed yet.")

	e.deploy(t, "success", "https://v1.example.test/")
	e.deploy(t, "failure", "")
	body := e.get(t, list, "", http.StatusOK)
	mustContain(t, body, "https://v1.example.test/", `rel="nofollow noopener"`, ">Live<", ">Latest<", `aria-label="Failed"`, `aria-label="Succeeded"`)
	history := e.get(t, page, "", http.StatusOK)
	failed, succeeded, live := strings.Index(history, `aria-label="Failed"`), strings.Index(history, `aria-label="Succeeded"`), strings.Index(history, "text-success border-success")
	if failed < 0 || succeeded < failed || live < succeeded || strings.Count(history, "text-success border-success") != 1 {
		t.Errorf("failed at %d, succeeded at %d, live at %d", failed, succeeded, live)
	}

	e.deploy(t, "success", "")
	mustNotContain(t, e.get(t, list, "", http.StatusOK), ">Latest<", "https://v1.example.test/")
	mustContain(t, e.get(t, e.base(), "", http.StatusOK), `href="`+list+`"`)
}

func TestEnvironmentPages_ADeletedEnvironmentKeepsItsHistory(t *testing.T) {
	e := newClaimEnv(t)
	page := e.base() + "/environments/production"
	e.deploy(t, "success", "")
	if err := e.svcs.CIEnvironment.Delete(context.Background(), e.repo(t), e.r.owner.id, "production"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.get(t, page, "", http.StatusOK), "This environment was deleted")
	mustContain(t, e.get(t, e.base()+"/environments", "", http.StatusOK), "No environments yet")
	mustNotContain(t, e.get(t, e.base(), "", http.StatusOK), "/actions/environments")
	e.get(t, e.base()+"/environments/never", e.r.owner.token, http.StatusNotFound)
}

func TestEnvironmentPages_WhoSeesWhat(t *testing.T) {
	e := newClaimEnv(t)
	if err := e.svcs.CIEnvironment.Update(context.Background(), e.repo(t), e.r.owner.id, "production",
		model.CIEnvironmentRules{RequireReview: true, WaitMinutes: 47}, []string{e.reader.name}); err != nil {
		t.Fatal(err)
	}
	run := e.dispatch(t)
	if got := e.decide(run, e.reader.token, "reject"); got != run {
		t.Fatal(got)
	}
	paths := []string{e.base() + "/environments", e.base() + "/environments/production"}
	for _, p := range paths {
		for _, token := range []string{"", e.writer.token} {
			mustNotContain(t, e.get(t, p, token, http.StatusOK), "ONLY", "Environment settings")
		}
		mustContain(t, e.get(t, p, e.r.owner.token, http.StatusOK), "Environment settings")
	}
	mustContain(t, e.get(t, paths[1], "", http.StatusOK), "Rejected by "+e.reader.name, "&lt;b&gt;ok&lt;/b&gt;")

	testutil.Exec(t, e.db, `UPDATE repositories SET private = true WHERE id = $1`, e.r.id)
	for _, p := range paths {
		e.get(t, p, "", http.StatusNotFound)
		e.get(t, p, e.reader.token, http.StatusNotFound)
		e.get(t, p, e.writer.token, http.StatusOK)
	}
}

func TestEnvironmentPages_TwentyToAPage(t *testing.T) {
	e := newClaimEnv(t)
	e.deploy(t, "success", "")
	testutil.Exec(t, e.db, `INSERT INTO workflow_jobs (run_id, attempt, job_key, name, status_context, status, timeout_minutes, environment, gate_at)
		SELECT run_id, 1, 'x' || n, 'copy-' || n, 'x' || n, 'failure', 5, 'PRODUCTION', gate_at + make_interval(secs => n)
		FROM workflow_jobs, generate_series(1, 20) n WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1) AND gate_at IS NOT NULL`, e.r.id)
	page := e.base() + "/environments/production"
	first := e.get(t, page, "", http.StatusOK)
	mustContain(t, first, "copy-20", "copy-1<", "production?page=2")
	mustNotContain(t, first, ">ship<")
	mustContain(t, e.get(t, page+"?page=2", "", http.StatusOK), ">ship<", fmt.Sprintf(`href="%s"`, page+"?page=1"))
	mustContain(t, e.get(t, page+"?page=3", "", http.StatusOK), "No more deployments.")
}

func TestEnvironmentPages_AnEarlierAttemptOpensItsOwnJob(t *testing.T) {
	e := newClaimEnv(t)
	run := e.dispatch(t)
	ship := e.claim(t, runnerapi.Protocol)
	e.finish(t, ship, runnerapi.FinishRequest{Result: "success"})
	e.finish(t, e.claim(t, runnerapi.Protocol), runnerapi.FinishRequest{Result: "success"})
	if err := e.svcs.WorkflowRun.Rerun(context.Background(), e.repo(t), ship.RunNumber, e.r.owner.id, false); err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf("%s?job=%d", run, ship.JobID)
	mustContain(t, e.get(t, e.base()+"/environments/production", "", http.StatusOK), link)
	mustContain(t, e.get(t, link, "", http.StatusOK), "Attempt 1 · Succeeded")
}
