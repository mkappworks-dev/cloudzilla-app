package handler_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (e *actionsEnv) repo(t *testing.T) *model.Repository {
	t.Helper()
	repo, err := e.svcs.Repo.GetByID(context.Background(), e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

// Starts a Run of a Workflow whose only Job deploys to production, as the writer.
func (e *actionsEnv) startDeployment(t *testing.T, r model.CIEnvironmentRules, reviewers ...string) (runURL string) {
	t.Helper()
	ctx := context.Background()
	e.createEnvironment(t, "production")
	if err := e.svcs.CIEnvironment.Update(ctx, e.repo(t), e.r.owner.id, "production", r, reviewers); err != nil {
		t.Fatal(err)
	}
	const deploy = "name: Deploy\non: workflow_dispatch\njobs:\n  ship:\n    runs-on: linux\n    environment: production\n    steps:\n      - run: make deploy\n"
	path := service.WorkflowDir + "/deploy.yml"
	if _, err := e.svcs.Code.CommitFile(ctx, service.FullViewOf(e.r.owner.name, e.r.name), "main", path, []byte(deploy), raceAuthor, "Add deploy"); err != nil {
		t.Fatal(err)
	}
	run, err := e.svcs.WorkflowRun.Dispatch(ctx, e.repo(t), e.writer.id, path, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	return e.base() + "/runs/" + strconv.Itoa(run.Number)
}

func (e *actionsEnv) decide(run, token, decision string) string {
	rr := e.req(http.MethodPost, run+"/review", token, url.Values{"decision": {decision}, "environment": {"production"}, "attempt": {"1"}, "comment": {"<b>ok</b>"}})
	if rr.Code != http.StatusSeeOther {
		return http.StatusText(rr.Code)
	}
	return rr.Header().Get("Location")
}

func TestDeployments_AReviewerDecidesOnTheRunPage(t *testing.T) {
	e := newActionsEnv(t)
	run := e.startDeployment(t, model.CIEnvironmentRules{RequireReview: true, AllowAdminBypass: true}, e.reader.name)

	mustContain(t, e.get(t, run, e.reader.token, http.StatusOK), "Review the deployment to production", "Approve and deploy", `value="reject"`, "Waiting for review",
		`data-dialog="gate:production"`, `<dialog id="gate:production"`)
	writer := e.get(t, run, e.writer.token, http.StatusOK)
	mustContain(t, writer, "waits for a decision by "+e.reader.name)
	mustNotContain(t, writer, "Approve and deploy", `value="bypass"`, "Approve and run", "data-dialog=")
	owner := e.get(t, run, e.r.owner.token, http.StatusOK)
	mustContain(t, owner, "Deploy without review", `value="bypass"`, `data-dialog="bypass-dialog:production"`, `<section id="gate:production"`)
	mustNotContain(t, owner, "Approve and deploy")
	anonymous := e.get(t, run, "", http.StatusOK)
	mustContain(t, anonymous, "waits for a reviewer&#39;s decision")
	mustNotContain(t, anonymous, run+"/review", e.reader.name)
	list := e.get(t, e.base(), e.writer.token, http.StatusOK)
	mustContain(t, list, "Waiting for review: production")
	mustNotContain(t, list, run+"/approve")

	if got := e.decide(run, e.writer.token, "approve"); got != run+"?err=review_forbidden" {
		t.Errorf("the writer = %s", got)
	}
	if rr := e.req(http.MethodPost, run+"/approve", e.writer.token, nil); rr.Header().Get("Location") != run+"?err=not_waiting" {
		t.Errorf("the fork approval = %s", rr.Header().Get("Location"))
	}
	if got := e.decide(run, "", "approve"); got == run {
		t.Error("a signed-out request approved")
	}
	if got := e.decide(run, e.reader.token, "approve"); got != run {
		t.Fatalf("the reviewer = %s", got)
	}
	page := e.get(t, run, e.writer.token, http.StatusOK)
	mustContain(t, page, "Approved by "+e.reader.name, "&lt;b&gt;ok&lt;/b&gt;", "Queued")
	if got := e.decide(run, e.reader.token, "reject"); got != run+"?err=review_done" {
		t.Errorf("a second decision = %s", got)
	}
}

func TestDeployments_AnAccessTokenNeverDecides(t *testing.T) {
	e := newActionsEnv(t)
	run := e.startDeployment(t, model.CIEnvironmentRules{RequireReview: true, AllowAdminBypass: true}, e.r.owner.name)
	soon := time.Now().Add(24 * time.Hour)
	raw, _, err := e.svcs.AccessToken.Create(context.Background(), e.r.owner.id, service.NewToken{Name: "all", Scopes: []string{model.ScopeRepoWrite}, ExpiresAt: &soon})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"approve", "reject", "bypass"} {
		if got := e.decide(run, raw, d); got != http.StatusText(http.StatusForbidden) {
			t.Errorf("%s with a token = %s", d, got)
		}
	}
}

func TestDeployments_AnAdministratorBypasses(t *testing.T) {
	e := newActionsEnv(t)
	run := e.startDeployment(t, model.CIEnvironmentRules{RequireReview: true, AllowAdminBypass: true, WaitMinutes: 60}, e.reader.name)
	if got := e.decide(run, e.r.owner.token, "bypass"); got != run {
		t.Fatalf("bypass = %s", got)
	}
	mustContain(t, e.get(t, run, e.writer.token, http.StatusOK), "Deployed without review by "+e.r.owner.name)
	mustContain(t, e.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK), "production")
}

func TestDispatchForm_AnEnvironmentInput(t *testing.T) {
	e := newActionsEnv(t)
	const wf = "on:\n  workflow_dispatch:\n    inputs:\n      to: {type: environment, required: true}\njobs:\n  ship:\n    runs-on: linux\n    steps:\n      - run: x\n"
	if _, err := e.svcs.Code.CommitFile(context.Background(), service.FullViewOf(e.r.owner.name, e.r.name), "main", service.WorkflowDir+"/to.yml", []byte(wf), raceAuthor, "Add to"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.get(t, e.base(), e.writer.token, http.StatusOK), "This repository has no environments yet")
	e.createEnvironment(t, "production")
	mustContain(t, e.get(t, e.base(), e.writer.token, http.StatusOK), `<option value="production"`)

	form := url.Values{"workflow": {"to.yml"}, "ref": {"main"}, "inputs_for": {"to.yml@main"}, "inputs.to": {"moon"}}
	rr := e.req(http.MethodPost, e.base()+"/dispatch", e.writer.token, form)
	mustContain(t, rr.Body.String(), "to must be one of the environments: production")
	api := e.call(t, http.MethodPost, "/api/v1/repos/"+e.r.owner.name+"/"+e.r.name+"/actions/dispatch", e.writer.token,
		map[string]any{"workflow": "to.yml", "ref": "main", "inputs": map[string]any{"to": "moon"}})
	wantCode(t, api, http.StatusUnprocessableEntity)
	mustContain(t, api.Body.String(), "to must be one of the environments: production")
}
