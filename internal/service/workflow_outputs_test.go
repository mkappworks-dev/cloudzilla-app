package service_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const outputsWorkflow = `on: push
jobs:
  build:
    runs-on: linux
    strategy: {fail-fast: false, matrix: {os: [a, b]}}
    outputs: {version: "${{ steps.v.outputs.version }}", other: x}
    steps: [{id: v, run: a}]
  deploy:
    needs: build
    if: always() && needs.build.outputs.version == '2'
    runs-on: linux
    env: {V: "${{ needs.build.outputs.version }}"}
    steps: [{run: b}]
  never:
    needs: build
    if: needs.build.outputs.version == '1'
    runs-on: linux
    steps: [{run: b}]
`

func (e *ciEnv) report(r *model.CIRunner, spec *runnerapi.JobSpec, result string, outputs map[string]string) {
	e.t.Helper()
	if err := e.svcs.CIRunner.Finish(testCtx, r, spec.JobID, runnerapi.FinishRequest{Result: result, Message: "", Outputs: outputs}); err != nil {
		e.t.Fatalf("finish %s: %v", spec.Name, err)
	}
}

func (e *ciEnv) outputValues(jobID int64) string {
	e.t.Helper()
	var v string
	if err := e.db.QueryRow(`SELECT output_values FROM workflow_jobs WHERE id = $1`, jobID).Scan(&v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *ciEnv) pushWorkflow(content string) {
	e.t.Helper()
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: content}), e.owner.id)
}

func TestOutputs_TheLastMatrixJobToFinishWins(t *testing.T) {
	e := newCIEnv(t, nil)
	e.pushWorkflow(outputsWorkflow)
	r := e.runner()
	first, second := e.claim(r, runnerapi.Protocol), e.claim(r, runnerapi.Protocol)
	if first.Steps[0].ID != "v" || first.Outputs["other"] != "x" {
		t.Fatalf("spec = %+v", first)
	}
	e.report(r, second, "success", map[string]string{"version": "1", "other": "kept", "undeclared": "x"})
	e.report(r, first, "success", map[string]string{"version": "2", "other": ""})

	run := e.onlyRun()
	if got := e.jobs(run); got["deploy"] != model.CIStatusQueued || got["never"] != model.CIStatusSkipped {
		t.Fatalf("jobs = %v", got)
	}
	spec := e.claim(r, runnerapi.Protocol)
	if want := map[string]string{"version": "2", "other": "kept"}; !maps.Equal(spec.NeedsOutputs["build"], want) {
		t.Errorf("needs outputs = %v, want %v", spec.NeedsOutputs, want)
	}
}

func TestOutputs_AFailedOnlyRerunReadsTheEarlierAttempt(t *testing.T) {
	e := newCIEnv(t, nil)
	e.pushWorkflow(outputsWorkflow)
	r := e.runner()
	for range 2 {
		e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"version": "2"})
	}
	e.report(r, e.claim(r, runnerapi.Protocol), "failure", nil)
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, e.onlyRun().Number, e.owner.id, true); err != nil {
		t.Fatal(err)
	}
	spec := e.claim(r, runnerapi.Protocol)
	if spec == nil || spec.Name != "deploy" || spec.NeedsOutputs["build"]["version"] != "2" {
		t.Errorf("spec = %+v", spec)
	}
}

func TestOutputs_TheServerDropsWhatTheRunnerShouldNotSend(t *testing.T) {
	const wf = "on: push\njobs:\n  a:\n    runs-on: linux\n    outputs: {a: x, b: x, c: x, d: x}\n    steps: [{run: a}]\n"
	token := "czw_" + strings.Repeat("0a", 32)
	for name, tt := range map[string]struct {
		result  string
		outputs map[string]string
		stored  string
		status  model.CIStatus
	}{
		"kept":                {"failure", map[string]string{"a": "1"}, `{"a": "1"}`, model.CIStatusFailure},
		"token, secret, NUL":  {"success", map[string]string{"a": "x" + token, "b": "x\x00", "c": "pre-hunter2-secret", "d": "ok"}, `{"d": "ok"}`, model.CIStatusSuccess},
		"a cancelled job":     {"cancelled", map[string]string{"a": "1"}, `{}`, model.CIStatusCancelled},
		"larger than allowed": {"success", map[string]string{"a": strings.Repeat("x", runnerapi.MaxOutputBytes)}, `{}`, model.CIStatusFailure},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCIEnv(t, nil)
			if err := e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "S", "hunter2-secret"); err != nil {
				t.Fatal(err)
			}
			e.pushWorkflow(wf)
			r := e.runner()
			spec := e.claim(r, runnerapi.Protocol)
			req := runnerapi.FinishRequest{Result: tt.result, Message: "said hunter2-secret and " + token, Outputs: tt.outputs}
			if err := e.svcs.CIRunner.Finish(testCtx, r, spec.JobID, req); err != nil {
				t.Fatal(err)
			}
			if got := e.outputValues(spec.JobID); got != tt.stored {
				t.Errorf("stored %.80s, want %s", got, tt.stored)
			}
			job := e.job(e.onlyRun(), "a")
			if job.Status != tt.status || strings.Contains(job.Message, "hunter2") || strings.Contains(job.Message, token) {
				t.Errorf("job = %s %q", job.Status, job.Message)
			}
		})
	}
}

func TestOutputs_AJobReadsABoundedAmount(t *testing.T) {
	e := newCIEnv(t, nil)
	e.pushWorkflow(`on: push
jobs:
  build:
    runs-on: linux
    strategy: {matrix: {n: [1, 2, 3, 4, 5, 6, 7, 8, 9]}}
    outputs: {v: x}
    steps: [{run: a}]
  deploy:
    needs: build
    if: always()
    runs-on: linux
    steps: [{run: b}]
`)
	r := e.runner()
	for range 9 {
		e.report(r, e.claim(r, runnerapi.Protocol), "success", map[string]string{"v": strings.Repeat("x", 1<<20-10)})
	}
	if job := e.job(e.onlyRun(), "deploy"); job.Status != model.CIStatusFailure || job.Message != "the outputs of the jobs it needs are over 8 MiB" {
		t.Errorf("deploy = %s %q", job.Status, job.Message)
	}
}
