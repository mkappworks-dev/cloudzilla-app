package service_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const calledPath = ".cloudzilla/workflows/called.yml"

const calledWorkflow = `on:
  workflow_call:
    inputs:
      env: {type: string, required: true}
      count: {type: number, default: 3}
    outputs:
      image: {value: "${{ jobs.build.outputs.image }}-${{ inputs.env }}"}
jobs:
  build:
    runs-on: linux
    outputs: {image: x}
    steps: [{run: "build ${{ inputs.env }}"}]
  check:
    needs: build
    if: needs.build.outputs.image == 'img' && inputs.count == 3
    runs-on: linux
    steps: [{run: check}]
`

const callingWorkflow = `on: push
jobs:
  first:
    runs-on: linux
    outputs: {name: x}
    steps: [{run: first}]
  call:
    needs: first
    uses: ./.cloudzilla/workflows/called.yml
    with: {env: "${{ needs.first.outputs.name }}"}
  last:
    needs: call
    runs-on: linux
    steps: [{run: "last ${{ needs.call.outputs.image }}"}]
`

func (e *ciEnv) pushCall(caller, called string) model.WorkflowRun {
	e.t.Helper()
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: caller, calledPath: called}), e.owner.id)
	run := e.runs()[0]
	if run.Error != "" {
		e.t.Fatal(run.Error)
	}
	return run
}

func (e *ciEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestCall_InputsNeedsAndOutputs(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(callingWorkflow, calledWorkflow)
	r := e.runner()
	if _, ok := e.status(run.SHA, "ci/call"); ok || e.statusOf(run.SHA, "ci/call / build") != "pending" {
		t.Error("want a status for each called job and none for the call")
	}
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"name": "prod"})
	if got := e.job(run, "call"); got.Status != model.CIStatusRunning || got.CallInputs["env"] != "prod" {
		t.Fatalf("call = %s %v", got.Status, got.CallInputs)
	}

	build := e.claim(r, runnerapi.Protocol)
	if build.Name != "call / build" || build.Inputs["env"] != "prod" || e.claim(r, runnerapi.Protocol) != nil {
		t.Fatalf("build = %+v", build)
	}
	e.report(r, build, "success", map[string]string{"image": "img"})
	check := e.claim(r, runnerapi.Protocol)
	if check == nil || check.Needs["build"] != "success" || check.NeedsOutputs["build"]["image"] != "img" {
		t.Fatalf("check = %+v", check)
	}
	if got := e.job(run, "last"); got.Status != model.CIStatusWaiting {
		t.Errorf("last = %s before the call ended", got.Status)
	}
	e.report(r, check, "success", nil)
	last := e.claim(r, runnerapi.Protocol)
	if last == nil || !maps.Equal(last.NeedsOutputs["call"], map[string]string{"image": "img-prod"}) || last.Needs["call"] != "success" {
		t.Fatalf("last = %+v", last)
	}
	e.report(r, last, "success", nil)
	if got := e.run(run.Number); got.Status != model.CIStatusSuccess {
		t.Errorf("run = %s", got.Status)
	}
}

func TestCall_AWrongInputFailsItsJobs(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(strings.Replace(callingWorkflow, "with: {env:", "with: {count: \"${{ github.actor }}\", env:", 1), calledWorkflow)
	e.finish(run, "first", model.CIStatusSuccess)
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "success", "call": "failure", "call / build": "failure", "call / check": "failure", "last": "skipped"})
	if got := e.job(run, "call / build"); !strings.Contains(got.Message, "count") {
		t.Errorf("message %q", got.Message)
	}
	if got := e.run(run.Number); got.Status != model.CIStatusFailure {
		t.Errorf("run = %s", got.Status)
	}
}

func TestCall_SkippedPostsSuccessForEachJob(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(strings.Replace(callingWorkflow, "    needs: first\n", "    needs: first\n    if: github.ref == 'x'\n", 1), calledWorkflow)
	e.finish(run, "first", model.CIStatusSuccess)
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "success", "call": "skipped", "call / build": "skipped", "call / check": "skipped", "last": "skipped"})
	for _, c := range []string{"ci/call / build", "ci/call / check"} {
		if got := e.statusOf(run.SHA, c); got != "success" {
			t.Errorf("%s = %q", c, got)
		}
	}
}

func TestCall_PathFilteredPostsSuccessForEachJob(t *testing.T) {
	e := newCIEnv(t, nil)
	first := e.commit(e.repo, "main", map[string]string{ciPath: strings.Replace(callingWorkflow, "on: push\n", "on: {push: {paths: ['api/**']}}\n", 1), calledPath: calledWorkflow})
	docs := e.commit(e.repo, "main", map[string]string{"docs/a.md": "a"})
	e.move("refs/heads/main", first, docs)
	for _, c := range []string{"ci/first", "ci/call / build", "ci/call / check", "ci/last"} {
		e.wantSkipped(docs, c)
	}
	if _, ok := e.status(docs.String(), "ci/call"); ok {
		t.Error("the calling job has a status")
	}
}

func TestCall_FailedOnlyRerun(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(callingWorkflow, calledWorkflow)
	r := e.runner()
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"name": "prod"})
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"image": "img"})
	e.report(r, e.claim(r, runnerapi.Protocol), "failure", nil)
	if got := e.run(run.Number); got.Status != model.CIStatusFailure || e.job(run, "call").Status != model.CIStatusFailure {
		t.Fatalf("run = %s, call = %s", got.Status, e.job(run, "call").Status)
	}
	e.must(e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, true))
	check := e.claim(r, runnerapi.Protocol)
	if check == nil || check.Name != "call / check" || check.Inputs["env"] != "prod" || check.NeedsOutputs["build"]["image"] != "img" {
		t.Fatalf("claimed %+v", check)
	}
	e.report(r, check, "success", nil)
	if last := e.claim(r, runnerapi.Protocol); last == nil || last.NeedsOutputs["call"]["image"] != "img-prod" {
		t.Errorf("last = %+v", last)
	}
}

func TestCall_FailedOnlyRerunRedoesACallThatFailedByItself(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(callingWorkflow, calledWorkflow)
	r := e.runner()
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"name": "prod"})
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"image": "img"})
	e.report(r, e.claim(r, runnerapi.Protocol), "success", nil)
	e.exec(`UPDATE workflow_jobs SET status = 'failure', message = 'outputs too large' WHERE run_id = $1 AND name = 'call'`, run.ID)
	e.exec(`UPDATE workflow_runs SET status = 'failure' WHERE id = $1`, run.ID)
	e.must(e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, true))
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "success", "call": "running", "call / build": "queued", "call / check": "waiting", "last": "waiting"})
}

func TestCall_FailedOnlyRerunOfWhatItNeedsRedoesAllItsJobs(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(callingWorkflow, calledWorkflow)
	e.finish(run, "first", model.CIStatusFailure)
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "failure", "call": "skipped", "call / build": "skipped", "call / check": "skipped", "last": "skipped"})
	e.must(e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, true))
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "queued", "call": "waiting", "call / build": "waiting", "call / check": "waiting", "last": "waiting"})
}

func TestCall_MatrixFailFastStopsTheOtherCalls(t *testing.T) {
	const caller = "on: push\njobs:\n  call:\n    strategy: {matrix: {n: [a, b]}}\n    uses: ./.cloudzilla/workflows/called.yml\n    with: {env: \"${{ matrix.n }}\"}\n"
	e := newCIEnv(t, nil)
	run := e.pushCall(caller, calledWorkflow)
	r := e.runner()
	a, b := e.claim(r, runnerapi.Protocol), e.claim(r, runnerapi.Protocol)
	if a.Inputs["env"] != "a" || b.Inputs["env"] != "b" {
		t.Fatalf("inputs %v %v", a.Inputs, b.Inputs)
	}
	e.report(r, a, "failure", nil)
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{
		"call (a)": "failure", "call (a) / build": "failure", "call (a) / check": "skipped",
		"call (b)": "cancelled", "call (b) / build": "cancelled", "call (b) / check": "skipped",
	})
}

func TestCall_Cancel(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall(callingWorkflow, calledWorkflow)
	r := e.runner()
	e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"name": "prod"})
	e.must(e.svcs.WorkflowRun.Cancel(testCtx, e.repo, run.Number, e.owner.id))
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"first": "success", "call": "cancelled", "call / build": "cancelled", "call / check": "cancelled", "last": "cancelled"})
}

func TestCall_SecretsAreTheMappedOnesOnly(t *testing.T) {
	const one = `on: push
jobs:
  call:
    uses: ./.cloudzilla/workflows/called.yml
    secrets: {key: "${{ secrets.DEPLOY }}"}
  all:
    uses: ./.cloudzilla/workflows/called.yml
    secrets: inherit
`
	const two = `on: {workflow_call: {secrets: {key: {required: false}}}}
jobs:
  a:
    runs-on: linux
    steps: [{run: x, env: {K: "${{ secrets.key }}", T: "${{ secrets.GITHUB_TOKEN }}"}}]
  b:
    uses: ./.cloudzilla/workflows/deep.yml
    secrets: {inner: "${{ secrets.key }}"}
`
	const three = "on: {workflow_call: {secrets: {inner: {}}}}\njobs:\n  c:\n    runs-on: linux\n    steps: [{run: \"${{ secrets.inner }}\"}]\n"
	e := newCIEnv(t, nil)
	stored := map[string]string{"DEPLOY": "deploy-value", "OTHER": "other-value", "GITHUB_TOKEN": "stored-token"}
	for n, v := range stored {
		e.must(e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, n, v))
	}
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: one, calledPath: two, ".cloudzilla/workflows/deep.yml": three}), e.owner.id)
	r := e.runner()
	want := map[string]map[string]string{
		"call / a": {"key": "deploy-value"}, "call / b / c": {"inner": "deploy-value"}, "all / a": stored, "all / b / c": {},
	}
	for range want {
		spec := e.claim(r, runnerapi.Protocol)
		if spec == nil {
			t.Fatalf("no job: %+v", e.jobs(e.onlyRun()))
		}
		if !maps.Equal(spec.Secrets, want[spec.Name]) || spec.WorkflowToken == "" {
			t.Errorf("%s got %v, want %v", spec.Name, spec.Secrets, want[spec.Name])
		}
	}
}

func TestCall_AForkRunPassesNoSecrets(t *testing.T) {
	e := newCIEnv(t, nil)
	e.must(e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "DEPLOY", "deploy-value"))
	run := e.pushCall("on: push\njobs:\n  call:\n    uses: ./.cloudzilla/workflows/called.yml\n    secrets: {key: \"${{ secrets.DEPLOY }}\", token: \"${{ secrets.GITHUB_TOKEN }}\"}\n",
		"on: {workflow_call: {secrets: {key: {}, token: {}}}}\njobs:\n  a:\n    runs-on: linux\n    steps: [{run: x}]\n")
	e.exec(`UPDATE workflow_runs SET no_secrets = TRUE WHERE id = $1`, run.ID)
	if spec := e.claim(e.runner(), runnerapi.Protocol); spec == nil || !maps.Equal(spec.Secrets, map[string]string{"token": spec.WorkflowToken}) || spec.WorkflowToken == "" {
		t.Errorf("spec = %+v", spec)
	}
}

func TestCall_EnvironmentSecretsReachItWithoutAMapping(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{RequireReview: true}, e.owner.name)
	e.must(e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "KEY", "repo-value"))
	e.must(e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "OTHER", "other-value"))
	e.must(e.svcs.CIEnvironment.SaveSecret(testCtx, e.repo, e.owner.id, "production", "KEY", "env-value"))
	run := e.pushCall("on: push\njobs:\n  call:\n    uses: ./.cloudzilla/workflows/called.yml\n    with: {where: production}\n    secrets: {KEY: \"${{ secrets.KEY }}\"}\n",
		"on: {workflow_call: {inputs: {where: {type: string}}, secrets: {KEY: {}}}}\njobs:\n  a:\n    runs-on: linux\n    environment: ${{ inputs.where }}\n    steps: [{run: x}]\n")
	r := e.runner()
	if job := e.job(run, "call / a"); !job.AwaitsReview() || e.claim(r, runnerapi.Protocol) != nil {
		t.Fatalf("job = %s %q", job.Status, job.Message)
	}
	other := e.collaborator("writer")
	e.environment("production", model.CIEnvironmentRules{RequireReview: true}, e.owner.name, other.name)
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); err != nil {
		e.must(e.decide(testCtx, run, other.id, model.DeploymentApproved))
	}
	if spec := e.claim(r, runnerapi.Protocol); spec == nil || !maps.Equal(spec.Secrets, map[string]string{"KEY": "env-value"}) {
		t.Errorf("spec = %+v", spec)
	}
}

func TestCall_AnotherOwnersWorkflowHasItsOwnCaches(t *testing.T) {
	e := newCacheEnv(t, nil)
	own := e.push("main")
	e.save(own, "deps", "trusted")
	other := *own
	other.CacheNamespace = "acme/ci"
	if got := e.restore(&other, cacheV1, "deps", "d"); got != "" {
		t.Errorf("restored %q across owners", got)
	}
	e.save(&other, "deps", "theirs")
	if got := e.restore(own, cacheV1, "deps"); got != "trusted" {
		t.Errorf("own cache = %q", got)
	}
	if got := e.restore(&other, cacheV1, "deps"); got != "theirs" {
		t.Errorf("their cache = %q", got)
	}
}

func TestCall_AWithdrawnWorkflowIsNotHandedOut(t *testing.T) {
	e := newCIEnv(t, nil)
	e.setPrivate(e.repo, true)
	sibling := e.ownedRepo(e.owner)
	e.setPrivate(sibling, true)
	e.exec(`UPDATE repositories SET share_ci_sources = TRUE WHERE id = $1`, sibling.ID)
	e.commit(sibling, "main", map[string]string{calledPath: "on: workflow_call\njobs:\n  a:\n    runs-on: linux\n    steps: [{run: x}]\n"})
	e.pushWorkflow("on: push\njobs:\n  call:\n    uses: " + sibling.OwnerName + "/" + sibling.Name + "/" + calledPath + "@main\n")
	run := e.onlyRun()
	if got := e.job(run, "call / a"); got.Status != model.CIStatusQueued {
		t.Fatalf("job = %s %q, run error %q", got.Status, got.Message, run.Error)
	}
	e.exec(`UPDATE repositories SET share_ci_sources = FALSE WHERE id = $1`, sibling.ID)
	if spec := e.claim(e.runner(), runnerapi.Protocol); spec != nil {
		t.Errorf("claimed %+v", spec)
	}
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"call": "failure", "call / a": "failure"})
}

func TestCall_FailingForAReasonOfItsOwnFailsTheRun(t *testing.T) {
	e := newCIEnv(t, nil)
	run := e.pushCall("on: push\njobs:\n  call:\n    uses: ./.cloudzilla/workflows/called.yml\n",
		"on: {workflow_call: {outputs: {all: {value: \"${{ jobs.a.outputs.v }}${{ jobs.b.outputs.v }}\"}}}}\njobs:\n"+
			"  a: {runs-on: linux, outputs: {v: x}, steps: [{run: x}]}\n  b: {runs-on: linux, outputs: {v: x}, steps: [{run: x}]}\n")
	r := e.runner()
	finish := func(size int) {
		for range 2 {
			e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"v": strings.Repeat("x", size)})
		}
	}
	finish(600 << 10)
	if got := e.run(run.Number); got.Status != model.CIStatusFailure || e.statusOf(run.SHA, "ci/call") != "failure" {
		t.Errorf("run = %s, status %q", got.Status, e.statusOf(run.SHA, "ci/call"))
	}
	e.must(e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false))
	finish(1)
	if got := e.run(run.Number); got.Status != model.CIStatusSuccess || e.statusOf(run.SHA, "ci/call") != "success" {
		t.Errorf("re-run = %s, status %q", got.Status, e.statusOf(run.SHA, "ci/call"))
	}
}

func TestSecretValues_HoldBothValuesOfOneName(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{})
	env, err := e.svcs.CIEnvironment.Get(testCtx, e.repo.ID, "production")
	e.must(err)
	e.must(e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "KEY", "repo-value"))
	e.must(e.svcs.CIEnvironment.SaveSecret(testCtx, e.repo, e.owner.id, "production", "KEY", "env-value"))
	if got, err := e.svcs.CISecret.SecretValues(testCtx, e.repo.ID, &env.ID); err != nil || !slices.Equal(got, []string{"env-value", "repo-value"}) {
		t.Errorf("values %q, %v", got, err)
	}
}
