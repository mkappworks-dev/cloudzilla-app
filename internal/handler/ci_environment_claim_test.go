package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const claimWorkflow = `on: workflow_dispatch
jobs:
  ship:
    runs-on: %[1]s
    environment: {name: Production, url: "https://x.test/"}
    outputs: {o: "${{ steps.s.outputs.o }}", ok: "${{ steps.s.outputs.ok }}"}
    steps: [{id: s, run: make deploy}]
  plain:
    runs-on: %[1]s
    needs: ship
    if: always()
    steps: [{run: make}]
`

type claimEnv struct {
	*actionsEnv
	token string
}

// KEY is set twice: on the repository and on production.
func newClaimEnv(t *testing.T) *claimEnv {
	t.Helper()
	ctx := context.Background()
	e := &claimEnv{actionsEnv: newActionsEnv(t)}
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'cancelled' WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'cancelled' WHERE repo_id = $1`, e.r.id)
	e.createEnvironment(t, "production")
	if err := e.svcs.CIEnvironment.Update(ctx, e.repo(t), e.r.owner.id, "production", model.CIEnvironmentRules{}, nil); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]string{"KEY": "repository-key", "SHARED": "repository-shared"} {
		if err := e.svcs.CISecret.Save(ctx, e.repo(t), e.r.owner.id, name, v); err != nil {
			t.Fatal(err)
		}
	}
	for name, v := range map[string]string{"KEY": "production-key", "ONLY": "production-only"} {
		if err := e.svcs.CIEnvironment.SaveSecret(ctx, e.repo(t), e.r.owner.id, "production", name, v); err != nil {
			t.Fatal(err)
		}
	}
	e.token = e.registerRunner(t, nil)
	return e
}

func (e *claimEnv) dispatch(t *testing.T) (runURL string) {
	t.Helper()
	ctx := context.Background()
	path := service.WorkflowDir + "/ship.yml"
	if _, err := e.svcs.Code.CommitFile(ctx, service.FullViewOf(e.r.owner.name, e.r.name), "main", path, []byte(fmt.Sprintf(claimWorkflow, e.label)+"# "+time.Now().String()+"\n"), raceAuthor, "Add ship"); err != nil {
		t.Fatal(err)
	}
	run, err := e.svcs.WorkflowRun.Dispatch(ctx, e.repo(t), e.writer.id, path, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s/runs/%d", e.base(), run.Number)
}

func (e *claimEnv) claim(t *testing.T, protocol int) *runnerapi.JobSpec {
	t.Helper()
	rr := e.call(t, http.MethodPost, "/api/runner/claim", e.token, runnerapi.ClaimRequest{Protocol: protocol})
	if rr.Code == http.StatusNoContent {
		return nil
	}
	wantCode(t, rr, http.StatusOK)
	spec := decodeBody[runnerapi.JobSpec](t, rr)
	return &spec
}

func (e *claimEnv) finish(t *testing.T, spec *runnerapi.JobSpec, req runnerapi.FinishRequest) {
	t.Helper()
	wantCode(t, e.call(t, http.MethodPost, jobPath(spec.JobID, "finish"), e.token, req), http.StatusNoContent)
}

func TestEnvironmentSecrets_ReachOnlyTheJobThatNamesIt(t *testing.T) {
	e := newClaimEnv(t)
	e.dispatch(t)
	ship := e.claim(t, runnerapi.Protocol)
	if got := fmt.Sprint(ship.Secrets); got != "map[KEY:production-key ONLY:production-only SHARED:repository-shared]" {
		t.Errorf("the deployment got %s", got)
	}
	e.finish(t, ship, runnerapi.FinishRequest{Result: "success"})
	if got := fmt.Sprint(e.claim(t, runnerapi.Protocol).Secrets); got != "map[KEY:repository-key SHARED:repository-shared]" {
		t.Errorf("a job without an environment got %s", got)
	}
}

func TestEnvironmentSecrets_WaitForTheApproval(t *testing.T) {
	e := newClaimEnv(t)
	if err := e.svcs.CIEnvironment.Update(context.Background(), e.repo(t), e.r.owner.id, "production", model.CIEnvironmentRules{RequireReview: true}, []string{e.reader.name}); err != nil {
		t.Fatal(err)
	}
	run := e.dispatch(t)
	if spec := e.claim(t, runnerapi.Protocol); spec != nil {
		t.Fatalf("claimed before the approval: %+v", spec)
	}
	if got := e.decide(run, e.reader.token, "approve"); got != run {
		t.Fatalf("approve = %s", got)
	}
	if spec := e.claim(t, runnerapi.Protocol); spec == nil || spec.Secrets["KEY"] != "production-key" {
		t.Errorf("after the approval = %+v", spec)
	}
}

func TestEnvironmentSecrets_NeverReachAForkRun(t *testing.T) {
	e := newClaimEnv(t)
	e.dispatch(t)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET no_secrets = TRUE WHERE repo_id = $1`, e.r.id)
	if spec := e.claim(t, runnerapi.Protocol); spec == nil || len(spec.Secrets) != 0 {
		t.Errorf("a fork run got %+v", spec)
	}
}

func TestEnvironmentSecrets_ADeletedEnvironmentNeverFallsBack(t *testing.T) {
	e := newClaimEnv(t)
	e.dispatch(t)
	// Straight from the table, as if the server stopped before it cancelled the Job.
	testutil.Exec(t, e.db, `DELETE FROM ci_environments WHERE repo_id = $1`, e.r.id)
	if spec := e.claim(t, runnerapi.Protocol); spec != nil {
		t.Errorf("claimed %s with %v", spec.Name, spec.Secrets)
	}
}

func TestEnvironmentSecrets_TheServerMasksThemAlone(t *testing.T) {
	e := newClaimEnv(t)
	run := e.dispatch(t)
	ship := e.claim(t, runnerapi.Protocol)
	logs := &logAPIEnv{runnerEnv: e.runnerEnv, spec: ship, run: ship.RunNumber}
	wantCode(t, logs.postLog(t, ship.Token, 0, 0, "leak production-only\n"), http.StatusOK)
	e.finish(t, ship, runnerapi.FinishRequest{Result: "success", Message: "said production-only",
		Outputs: map[string]string{"o": "x-production-only", "ok": "1"}, EnvironmentURL: "https://x.test/?k=production-only"})
	rr := logs.raw(t, http.MethodGet, fmt.Sprintf("%s/jobs/%d/logs", logs.apiBase(), ship.JobID), e.r.owner.token, "", nil)
	wantCode(t, rr, http.StatusOK)
	job := e.job(t, ship.JobID)
	var outputs string
	if err := e.db.QueryRow(`SELECT output_values FROM workflow_jobs WHERE id = $1`, job.ID).Scan(&outputs); err != nil {
		t.Fatal(err)
	}
	if all := rr.Body.String() + job.Message + outputs + job.EnvironmentURL + e.get(t, run, e.r.owner.token, http.StatusOK); strings.Contains(all, "production-only") {
		t.Errorf("message %q, outputs %s, url %q, log %s", job.Message, outputs, job.EnvironmentURL, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "leak ***") || !strings.Contains(outputs, `"ok"`) || job.EnvironmentURL != "" {
		t.Errorf("outputs %s, url %q, log %s", outputs, job.EnvironmentURL, rr.Body)
	}
}

func TestEnvironmentURL_IsCheckedAgainOnTheServer(t *testing.T) {
	for sent, want := range map[string]string{"https://app.example.test/v2": "https://app.example.test/v2", "javascript:alert(1)": "", "https://x/ y": ""} {
		t.Run(sent, func(t *testing.T) {
			e := newClaimEnv(t)
			run := e.dispatch(t)
			ship := e.claim(t, runnerapi.Protocol)
			e.finish(t, ship, runnerapi.FinishRequest{Result: "success", EnvironmentURL: sent})
			if got := e.job(t, ship.JobID).EnvironmentURL; got != want {
				t.Errorf("url = %q", got)
			}
			page := e.get(t, run, "", http.StatusOK)
			if strings.Contains(page, sent) != (want != "") {
				t.Errorf("the page shows %q: %v", sent, want == "")
			}
		})
	}
}

func TestEnvironmentURL_AnOldRunnerIsNamedOnTheRunPage(t *testing.T) {
	e := newClaimEnv(t)
	run := e.dispatch(t)
	if spec := e.claim(t, 1); spec != nil {
		t.Fatalf("a protocol 1 runner got %+v", spec)
	}
	mustContain(t, e.get(t, run, e.writer.token, http.StatusOK), "Needs a newer cz-runner")
}
