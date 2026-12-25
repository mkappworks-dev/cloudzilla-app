package service_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const inputsWorkflow = `on:
  push:
  workflow_dispatch:
    inputs:
      version: {required: true}
      dry_run: {type: boolean, default: true}
      target: {type: choice, options: [staging, production], default: staging}
      count: {type: number, default: 3}
concurrency: release-${{ inputs.target }}
jobs:
  build:
    runs-on: linux
    steps:
      - run: make ${{ inputs.version }}
  publish:
    runs-on: linux
    if: ${{ !inputs.dry_run }}
    steps:
      - run: make publish
`

func TestDispatchInputs_ResolvedStoredAndUsedInExpressions(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: inputsWorkflow})

	run, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main", map[string]string{"version": "1.2"})
	if err != nil {
		t.Fatal(err)
	}

	got := e.run(run.Number)
	want := map[string]any{"version": "1.2", "dry_run": true, "target": "staging", "count": 3.0}
	if !reflect.DeepEqual(got.Inputs, want) {
		t.Errorf("stored inputs = %#v, want %#v", got.Inputs, want)
	}
	if got.ConcurrencyGrp != "release-staging" {
		t.Errorf("concurrency group = %q", got.ConcurrencyGrp)
	}
	wantJobs(t, e.jobs(got), map[string]model.CIStatus{"build": model.CIStatusQueued, "publish": model.CIStatusSkipped})
}

func TestDispatchInputs_InvalidOnesStartNothing(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: inputsWorkflow})

	_, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main",
		map[string]string{"target": "moon", "count": "few", "nope": "x"})

	var invalid *service.DispatchInputsError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want DispatchInputsError", err)
	}
	var names []string
	for _, in := range invalid.Inputs {
		names = append(names, in.Name)
	}
	if want := []string{"version", "target", "count", "nope"}; !reflect.DeepEqual(names, want) {
		t.Errorf("invalid inputs = %v, want %v", names, want)
	}
	if n := len(e.runs()); n != 0 {
		t.Errorf("a refused dispatch made %d runs", n)
	}
}

func TestDispatchInputs_PushOfTheSameWorkflowHasNone(t *testing.T) {
	e := newCIEnv(t, nil)
	sha := e.commit(e.repo, "main", map[string]string{ciPath: inputsWorkflow})
	e.pushBranch("main", sha, e.owner.id)
	run := e.onlyRun()
	if run.Inputs != nil {
		t.Errorf("inputs = %v, want none", run.Inputs)
	}
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"build": model.CIStatusQueued, "publish": model.CIStatusQueued})
}

func TestDispatchInputs_RerunKeepsThemAndTheRunnerGetsThemTyped(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: inputsWorkflow})
	run, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main", map[string]string{"version": "1.2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Cancel(testCtx, e.repo, run.Number, e.owner.id); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	wantJobs(t, e.jobs(*run), map[string]model.CIStatus{"build": model.CIStatusQueued, "publish": model.CIStatusSkipped})

	reg, err := e.svcs.CIRunner.CreateRegistrationToken(testCtx, e.repo, e.owner.id)
	if err != nil {
		t.Fatal(err)
	}
	runner, _, err := e.svcs.CIRunner.Register(testCtx, reg, "r1", []string{"linux"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := e.svcs.CIRunner.Claim(testCtx, runner, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol})
	if err != nil || spec == nil {
		t.Fatalf("claim: %v %v", spec, err)
	}
	if spec.Inputs["dry_run"] != true || spec.Inputs["count"] != 3.0 || spec.Inputs["version"] != "1.2" {
		t.Errorf("job spec inputs = %#v", spec.Inputs)
	}
}

func TestDispatchInputs_AnEnvironmentIsKeptInItsOwnSpelling(t *testing.T) {
	e := newCIEnv(t, nil)
	if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, "Production"); err != nil {
		t.Fatal(err)
	}
	e.commit(e.repo, "main", map[string]string{ciPath: "on:\n  workflow_dispatch:\n    inputs:\n      to: {type: environment}\n" +
		"jobs:\n  ship:\n    runs-on: linux\n    environment: ${{ inputs.to }}\n    steps:\n      - run: x\n"})
	run, err := e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main", map[string]string{"to": "production"})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.run(run.Number).Inputs["to"]; got != "Production" {
		t.Errorf("stored %v", got)
	}
	if got := e.job(*run, "ship"); got.Environment != "Production" || got.Status != model.CIStatusQueued {
		t.Errorf("job = %+v", got)
	}
	_, err = e.svcs.WorkflowRun.Dispatch(testCtx, e.repo, e.owner.id, ciPath, "main", map[string]string{"to": "moon"})
	var invalid *service.DispatchInputsError
	if !errors.As(err, &invalid) || invalid.Inputs[0].Message != "to must be one of the environments: Production" {
		t.Errorf("err = %v", err)
	}
}
