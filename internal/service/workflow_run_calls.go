package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// releaseCall lets a calling Job go: its inputs can hold what the Jobs it needs put out, so they are worked out now.
func (s *WorkflowRunService) releaseCall(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, call *model.WorkflowJob, in releaseInput, status model.CIStatus, msg string) error {
	if status != model.CIStatusQueued {
		return s.stopJob(ctx, tx, run, repo, in.jobs, call, status, msg)
	}
	if err := in.load(ctx, call.Needs); err != nil {
		return err
	}
	exprs, _ := s.jobContext(ctx, run, repo, call, in)
	given, size := map[string]string{}, 0
	for _, name := range slices.Sorted(maps.Keys(call.Call.With)) {
		v, err := workflow.Interpolate(call.Call.With[name], exprs)
		if err != nil {
			return s.stopJob(ctx, tx, run, repo, in.jobs, call, model.CIStatusFailure, "input "+name+": "+err.Error())
		}
		if size += len(v); size > workflow.MaxEnvBytes {
			return s.stopJob(ctx, tx, run, repo, in.jobs, call, model.CIStatusFailure, "the inputs are over the limit of 4 MiB")
		}
		given[name] = v
	}
	inputs, bad := workflow.ResolveInputs(call.Call.Inputs, given)
	if len(bad) > 0 {
		return s.stopJob(ctx, tx, run, repo, in.jobs, call, model.CIStatusFailure, "inputs: "+(&DispatchInputsError{bad}).Error())
	}
	if err := tx.StartCall(ctx, call.ID, inputs); err != nil {
		return err
	}
	call.Status, call.CallInputs = model.CIStatusRunning, inputs
	return nil
}

// stopJob ends a Job, and with a calling one every Job below it that has not finished.
func (s *WorkflowRunService) stopJob(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, jobs []model.WorkflowJob, job *model.WorkflowJob, status model.CIStatus, msg string) error {
	if job.Call != nil {
		for i := range jobs {
			if jobs[i].Parent != job.Name || jobs[i].Status.Finished() {
				continue
			}
			below := status
			if below != model.CIStatusFailure {
				below = stoppedStatus(jobs[i].Status)
			}
			if err := s.stopJob(ctx, tx, run, repo, jobs, &jobs[i], below, msg); err != nil {
				return err
			}
		}
	}
	return s.setJobStatus(ctx, tx, run, repo, job, status, msg)
}

// A Job that never started was skipped.
func stoppedStatus(st model.CIStatus) model.CIStatus {
	if st == model.CIStatusRunning {
		return model.CIStatusCancelled
	}
	return model.CIStatusSkipped
}

// endCall gives a calling Job the result and the outputs of its Jobs once all of them have finished.
func (s *WorkflowRunService) endCall(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, call *model.WorkflowJob, in releaseInput) (bool, error) {
	var keys []string
	results := map[string]bool{}
	for _, j := range in.jobs {
		if j.Parent != call.Name {
			continue
		}
		if !j.Status.Finished() {
			return false, nil
		}
		results[string(j.Status)] = true
		keys = append(keys, j.JobKey)
	}
	status := model.CIStatusSkipped
	for _, st := range []model.CIStatus{model.CIStatusSuccess, model.CIStatusCancelled, model.CIStatusFailure} {
		if results[string(st)] {
			status = st
		}
	}
	if len(call.Outputs) == 0 {
		return true, s.setJobStatus(ctx, tx, run, repo, call, status, "")
	}
	total := 0
	for _, j := range outputJobs(keys, in.jobs) {
		total += j.OutputBytes
	}
	if total > maxNeedsOutputBytes {
		return true, s.setJobStatus(ctx, tx, run, repo, call, model.CIStatusFailure, fmt.Sprintf("the outputs of its jobs are over %d MiB", maxNeedsOutputBytes>>20))
	}
	below, err := needsOutputs(ctx, tx, keys, in.jobs)
	if err != nil {
		return false, err
	}
	outputs := map[string]map[string]string{}
	for key, v := range below {
		outputs[strings.TrimPrefix(key, call.Name+workflow.CallSeparator)] = v
	}
	exprs := workflow.Context{GitHub: s.githubContext(ctx, run, repo), Inputs: call.CallInputs, Jobs: outputs, CompareBudget: in.compares}
	values, size := map[string]string{}, 0
	for _, name := range slices.Sorted(maps.Keys(call.Outputs)) {
		v, err := workflow.Interpolate(call.Outputs[name], exprs)
		if err != nil {
			return true, s.setJobStatus(ctx, tx, run, repo, call, model.CIStatusFailure, "output "+name+": "+err.Error())
		}
		if v == "" {
			continue
		}
		if size += len(name) + len(v); size > runnerapi.MaxOutputBytes {
			return true, s.setJobStatus(ctx, tx, run, repo, call, model.CIStatusFailure, "the outputs are larger than 1 MiB")
		}
		values[name] = v
	}
	if err := tx.SetJobOutputs(ctx, call.ID, values); err != nil {
		return false, err
	}
	call.OutputBytes = size
	return true, s.setJobStatus(ctx, tx, run, repo, call, status, "")
}
