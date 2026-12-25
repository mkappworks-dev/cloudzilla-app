package service_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const deployWorkflow = "on: [push, pull_request, workflow_dispatch]\njobs:\n  build:\n    runs-on: linux\n    steps:\n      - run: make\n" +
	"  deploy:\n    runs-on: linux\n    needs: build\n    environment: Production\n    steps:\n      - run: make deploy\n"

type gateEnv struct {
	*cronEnv
}

func newGateEnv(t *testing.T) *gateEnv {
	e := &gateEnv{newCronEnv(t)}
	e.now = time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	return e
}

func (e *gateEnv) environment(name string, r model.CIEnvironmentRules, reviewers ...string) {
	e.t.Helper()
	if _, err := e.svcs.CIEnvironment.Get(testCtx, e.repo.ID, name); errors.Is(err, service.ErrEnvironmentNotFound) {
		if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, name); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := e.svcs.CIEnvironment.Update(testCtx, e.repo, e.owner.id, name, r, reviewers); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gateEnv) push(branch, workflow string) model.WorkflowRun {
	e.t.Helper()
	sha := e.commit(e.repo, branch, map[string]string{ciPath: workflow + "# " + e.now.String() + time.Now().String() + "\n"})
	e.pushBranch(branch, sha, e.owner.id)
	return e.runs()[0]
}

// Pushes and passes the build, so that deploy meets the gate.
func (e *gateEnv) atGate(branch string) model.WorkflowRun {
	e.t.Helper()
	run := e.push(branch, deployWorkflow)
	e.finish(run, "build", model.CIStatusSuccess)
	return e.run(run.Number)
}

func (e *gateEnv) sweep(after time.Duration) {
	e.t.Helper()
	e.now = e.now.Add(after)
	if err := e.svcs.WorkflowRun.SweepGates(testCtx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gateEnv) want(run model.WorkflowRun, runStatus model.CIStatus, job string, jobStatus model.CIStatus, message string) {
	e.t.Helper()
	if got := e.run(run.Number); got.Status != runStatus {
		e.t.Errorf("run #%d = %q, want %q", run.Number, got.Status, runStatus)
	}
	j := e.job(run, job)
	if j.Status != jobStatus || j.Message != message {
		e.t.Errorf("job %s = %q %q, want %q %q", job, j.Status, j.Message, jobStatus, message)
	}
}

var review = model.CIEnvironmentRules{RequireReview: true}

func TestGate_AnOpenEnvironmentLetsTheJobThrough(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{})
	run := e.atGate("main")
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	if j := e.job(run, "deploy"); j.Environment != "production" || j.GateAt == nil {
		t.Errorf("job = %q at %v, want the environment's own spelling", j.Environment, j.GateAt)
	}
}

func TestGate_NamesThatCannotDeployFailTheJob(t *testing.T) {
	for name, tt := range map[string]struct{ expr, message string }{
		"unknown": {"nowhere", "no environment named nowhere: create it under Settings, CI/CD"},
		"empty":   {"${{ inputs.target }}", "the environment name is empty"},
		"invalid": {"${{ format('a/{0}', github.ref_name) }}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newGateEnv(t)
			run := e.push("main", "on: push\njobs:\n  deploy:\n    runs-on: linux\n    environment: "+tt.expr+"\n    steps:\n      - run: x\n")
			j := e.job(run, "deploy")
			if j.Status != model.CIStatusFailure || tt.message != "" && j.Message != tt.message {
				t.Errorf("job = %q %q", j.Status, j.Message)
			}
		})
	}
}

func TestGate_ReviewHoldsTheJobAndFreesTheSlot(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	run := e.atGate("main")
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	if cs, _ := e.status(run.SHA, "ci/deploy"); cs.State != model.CommitStatusPending || cs.Description != "Waiting for review: production" {
		t.Errorf("commit status = %+v", cs)
	}
	if j, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil); err != nil || j != nil {
		t.Fatalf("a held job was claimed: %+v (%v)", j, err)
	}
	if err := e.svcs.WorkflowRun.Approve(testCtx, e.repo, run.Number, e.owner.id); !errors.Is(err, service.ErrRunNotWaiting) {
		t.Errorf("the fork approval passed a gate: %v", err)
	}
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
}

func TestGate_TheTimerReleasesTheJob(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{WaitMinutes: 30})
	run := e.atGate("main")
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting until 09:30 UTC")
	e.sweep(29 * time.Minute)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting until 09:30 UTC")
	e.sweep(time.Minute)
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
}

func TestGate_AReviewAndATimerBothHaveToPass(t *testing.T) {
	e := newGateEnv(t)
	r := review
	r.WaitMinutes = 30
	e.environment("production", r, e.owner.name)
	run := e.atGate("main")
	e.sweep(time.Hour)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")

	r.RequireReview = false
	e.environment("production", r, e.owner.name)
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
}

func TestGate_RefRules(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{RestrictRefs: true, BranchPatterns: []string{"main"}, TagPatterns: []string{"v*"}})
	tag := func(name string) model.WorkflowRun {
		sha := e.commit(e.repo, "main", map[string]string{ciPath: deployWorkflow + "# " + name + "\n"})
		e.svcs.WorkflowRun.OnPush(testCtx, e.repo, e.owner.id, []*packp.Command{{Name: plumbing.NewTagReferenceName(name), New: sha}})
		run := e.runs()[0]
		e.finish(run, "build", model.CIStatusSuccess)
		return run
	}
	e.want(e.atGate("main"), model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	e.want(e.atGate("feature"), model.CIStatusFailure, "deploy", model.CIStatusFailure, "branch feature may not deploy to production")
	e.want(tag("v1"), model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	e.want(tag("main"), model.CIStatusFailure, "deploy", model.CIStatusFailure, "tag main may not deploy to production")
}

func TestGate_APullRequestIsNotABranch(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{RestrictRefs: true, BranchPatterns: []string{"**"}, TagPatterns: []string{"**"}})
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	sha := e.commit(e.repo, "feature", map[string]string{ciPath: deployWorkflow})
	pr := &model.PullRequest{RepoID: e.repo.ID, AuthorID: e.owner.id, Title: "t", State: model.PRStateOpen, HeadBranch: "feature", BaseBranch: "main", HeadSHA: sha.String()}
	if err := store.NewPullStore(e.db).Create(testCtx, pr); err != nil {
		t.Fatal(err)
	}
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, e.repo, pr, "opened", e.owner.id)
	run := e.onlyRun()
	e.finish(run, "build", model.CIStatusSuccess)
	e.want(run, model.CIStatusFailure, "deploy", model.CIStatusFailure, "a pull request may not deploy to production")
}

func TestGate_AForkRunNeverReachesIt(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, "production"); err != nil {
		t.Fatal(err)
	}
	sha := e.commit(e.fork, "fix-x", map[string]string{ciPath: deployWorkflow})
	e.svcs.WorkflowRun.OnPush(testCtx, e.fork, e.forker.id, []*packp.Command{{Name: plumbing.NewBranchReferenceName("fix-x"), New: sha}})
	run := e.runs()[0]
	if err := e.svcs.WorkflowRun.Approve(testCtx, e.repo, run.Number, e.owner.id); err != nil {
		t.Fatal(err)
	}
	e.finish(run, "build", model.CIStatusSuccess)
	if j := e.job(run, "deploy"); j.Status != model.CIStatusFailure || j.Message != "a pull request from a fork can't deploy" || j.GateAt != nil {
		t.Errorf("job = %q %q, gate %v", j.Status, j.Message, j.GateAt)
	}
}

func TestGate_ATightenedRuleAppliesToAWaitingJob(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{WaitMinutes: 30})
	run := e.atGate("main")
	e.environment("production", model.CIEnvironmentRules{WaitMinutes: 30, RequireReview: true}, e.owner.name)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.sweep(time.Hour)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.environment("production", model.CIEnvironmentRules{RestrictRefs: true, BranchPatterns: []string{"release"}})
	e.want(run, model.CIStatusFailure, "deploy", model.CIStatusFailure, "branch main may not deploy to production")
}

func TestGate_TwoInstancesAdvanceOneTimerOnce(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{WaitMinutes: 5})
	run := e.atGate("main")
	e.now = e.now.Add(5 * time.Minute)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := e.svcs.WorkflowRun.SweepGates(testCtx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	if n := len(e.jobs(run)); n != 2 {
		t.Errorf("%d jobs", n)
	}
	e.sweep(0)
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
}

func TestGate_ANewerRunSupersedesAtTheGate(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	first := e.atGate("main")
	second := e.push("main", deployWorkflow)
	e.want(first, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")

	third := e.push("main", deployWorkflow)
	e.finish(third, "build", model.CIStatusSuccess)
	e.want(first, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "Superseded by run #3")
	e.want(third, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	if got := e.run(second.Number); got.Status != model.CIStatusCancelled {
		t.Errorf("the queued run #2 = %q", got.Status)
	}

	other := e.atGate("release")
	e.want(third, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.want(other, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
}

func TestGate_AnOlderRunThatArrivesLateGivesWay(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	slow := e.push("main", deployWorkflow)
	if _, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil); err != nil {
		t.Fatal(err)
	}
	fast := e.atGate("main")
	e.finish(slow, "build", model.CIStatusSuccess)
	e.want(slow, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "Superseded by run #2")
	e.want(fast, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")

	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, slow.Number, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	e.finish(slow, "build", model.CIStatusSuccess)
	e.want(slow, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
}

func TestGate_RunsStartedByHandAreLeftAlone(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	e.atGate("main")
	byHand, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.finish(*byHand, "build", model.CIStatusSuccess)
	e.want(e.run(1), model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.atGate("main")
	e.want(*byHand, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.want(e.run(1), model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "Superseded by run #3")
}

func TestGate_NobodyReviewedIt(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	run := e.atGate("main")
	e.sweep(30*24*time.Hour - time.Minute)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.sweep(time.Minute)
	e.want(run, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "nobody reviewed it")
}

func TestGate_DeletingTheEnvironmentCancelsWhatWaitsForIt(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	held := e.atGate("main")
	e.environment("staging", model.CIEnvironmentRules{})
	queued := e.push("feature", strings.ReplaceAll(deployWorkflow, "Production", "staging"))
	e.finish(queued, "build", model.CIStatusSuccess)
	for _, name := range []string{"production", "staging"} {
		if err := e.svcs.CIEnvironment.Delete(testCtx, e.repo, e.owner.id, name); err != nil {
			t.Fatal(err)
		}
	}
	e.want(held, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "the environment production was deleted")
	e.want(queued, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "the environment staging was deleted")
}

func TestGate_CancelInProgressReachesAHeldRun(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	workflow := "concurrency:\n  group: deploy\n  cancel-in-progress: true\n" + deployWorkflow
	first := e.push("main", workflow)
	e.finish(first, "build", model.CIStatusSuccess)
	e.push("main", workflow)
	e.want(first, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "Superseded by run #2")
}

func TestGate_AHeldRunLeavesItsSlotToOthers(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	held := e.push("main", deployWorkflow)
	job, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil)
	if err != nil || job == nil {
		t.Fatalf("claim: %+v (%v)", job, err)
	}
	if n := e.liveRuns(); n != 1 {
		t.Fatalf("%d live runs", n)
	}
	e.finish(held, "build", model.CIStatusSuccess)
	if n := e.liveRuns(); n != 0 {
		t.Errorf("a held run counts as running (%d)", n)
	}
	e.environment("production", model.CIEnvironmentRules{})
	e.want(held, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	if got := e.run(held.Number); got.FinishedAt != nil || got.StartedAt == nil {
		t.Errorf("run = %+v", got)
	}
}

func (e *gateEnv) liveRuns() int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM workflow_runs WHERE repo_id = $1 AND status = 'running'`, e.repo.ID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestRunStarters_FollowTheWorkflowTokenBackToAPerson(t *testing.T) {
	e := newGateEnv(t)
	first := e.push("main", deployWorkflow)
	bot := e.actionsBot()
	ctx := jobgrant.With(testCtx, jobgrant.Grant{RepoID: e.repo.ID, JobID: e.job(first, "build").ID, BotID: bot, RepoReadable: true,
		Permissions: jobgrant.All(jobgrant.Write)}, jobgrant.AccessWrite)
	run, err := e.svcs.WorkflowRun.Dispatch(ctx, e.repo, bot, ciPath, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.run(run.Number); !got.StartedBy(e.owner.id) || !got.StartedBy(bot) {
		t.Errorf("starters = %v", got.Starters)
	}
	helper := e.user()
	if err := e.svcs.Repo.AddCollaborator(testCtx, e.repo, e.owner.id, helper.name, "writer"); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Cancel(testCtx, e.repo, run.Number, helper.id); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, helper.id, false); err != nil {
		t.Fatal(err)
	}
	if got := e.run(run.Number); !got.StartedBy(helper.id) || !got.StartedBy(e.owner.id) {
		t.Errorf("starters after a re-run = %v", got.Starters)
	}
}

func TestGate_ARollbackThatWaitsIsNotSuperseded(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{})
	old := e.atGate("main")
	e.finish(old, "deploy", model.CIStatusSuccess)
	e.environment("production", review, e.owner.name)
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, old.Number, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	e.finish(old, "build", model.CIStatusSuccess)
	newer := e.atGate("main")
	e.want(old, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
	e.want(newer, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
}

func TestGate_RunsThatMissedEachOtherAreSortedOutAtTheApproval(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	older, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, e.workflowOnMain(), "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.finish(*older, "build", model.CIStatusSuccess)
	e.atGate("main")
	// By hand it was left alone; as a push it is a Run whose arrival the newer one did not see.
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET event = 'push' WHERE id = $1`, older.ID)
	if err := e.svcs.WorkflowRun.ReviewDeployment(testCtx, e.repo, older.Number, e.owner.id, service.DeploymentDecisionInput{
		Environment: "production", Attempt: 1, Decision: model.DeploymentApproved}); err != nil {
		t.Fatal(err)
	}
	e.want(*older, model.CIStatusCancelled, "deploy", model.CIStatusCancelled, "Superseded by run #2")
}

func (e *gateEnv) workflowOnMain() string {
	e.t.Helper()
	e.commit(e.repo, "main", map[string]string{ciPath: deployWorkflow})
	return ciPath
}

func TestGate_TheSweepAsksForAReviewThatAChangeMissed(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{WaitMinutes: 30})
	run := e.atGate("main")
	testutil.Exec(t, e.db, `UPDATE ci_environments SET require_review = TRUE WHERE repo_id = $1`, e.repo.ID)
	e.sweep(15 * time.Second)
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting for review: production")
}
