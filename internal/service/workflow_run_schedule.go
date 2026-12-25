package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (s *WorkflowRunService) advance(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository) error {
	if run.AwaitsApproval() {
		return nil
	}
	jobs, err := tx.CurrentJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	in := releaseInput{jobs: jobs, reader: tx, outputs: map[string]map[string]string{}, compares: workflow.NewCompareBudget()}
	for moved := true; moved; {
		moved = false
		if err := s.failFast(ctx, tx, run, repo, jobs); err != nil {
			return err
		}
		for i := range jobs {
			if jobs[i].Call != nil && jobs[i].Status == model.CIStatusRunning {
				ended, err := s.endCall(ctx, tx, run, repo, &jobs[i], in)
				if err != nil {
					return err
				}
				moved = moved || ended
				continue
			}
			if jobs[i].Status != model.CIStatusWaiting {
				continue
			}
			status, msg, ready, err := s.release(ctx, run, repo, &jobs[i], in)
			if err != nil {
				return err
			}
			if ready && status == model.CIStatusQueued && jobs[i].EnvironmentExpr != "" {
				if status, msg, ready, err = s.gate(ctx, tx, run, repo, &jobs[i], in); err != nil {
					return err
				}
			}
			if !ready {
				continue
			}
			if jobs[i].Call != nil {
				err = s.releaseCall(ctx, tx, run, repo, &jobs[i], in, status, msg)
			} else {
				err = s.setJobStatus(ctx, tx, run, repo, &jobs[i], status, msg)
			}
			if err != nil {
				return err
			}
			moved = true
		}
	}
	return s.syncRunStatus(ctx, tx, run, jobs)
}

const failFastPrefix = "fail-fast: "

// A running sibling is cancelled, which the runner learns from its next heartbeat.
func (s *WorkflowRunService) failFast(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, jobs []model.WorkflowJob) error {
	failed := map[string]string{}
	for _, j := range jobs {
		if j.FailFast && len(j.Matrix) > 0 && j.Status == model.CIStatusFailure {
			failed[j.JobKey] = j.Name
		}
	}
	for i := range jobs {
		j := &jobs[i]
		name, ok := failed[j.JobKey]
		if !ok || j.Status.Finished() || len(j.Matrix) == 0 {
			continue
		}
		if err := s.stopJob(ctx, tx, run, repo, jobs, j, stoppedStatus(j.Status), failFastPrefix+name+" failed"); err != nil {
			return err
		}
	}
	return nil
}

type releaseInput struct {
	jobs     []model.WorkflowJob
	reader   jobOutputReader
	outputs  map[string]map[string]string
	compares *int
}

func (in releaseInput) load(ctx context.Context, needs []string) error {
	for _, key := range needs {
		if _, ok := in.outputs[key]; ok {
			continue
		}
		got, err := needsOutputs(ctx, in.reader, []string{key}, in.jobs)
		if err != nil {
			return err
		}
		in.outputs[key] = got[key]
	}
	return nil
}

func (in releaseInput) caller(job *model.WorkflowJob) *model.WorkflowJob {
	return callerOf(job, in.jobs)
}

func callerOf(job *model.WorkflowJob, all []model.WorkflowJob) *model.WorkflowJob {
	if job.Parent == "" {
		return nil
	}
	for i := range all {
		if all[i].Name == job.Parent {
			return &all[i]
		}
	}
	return nil
}

func (in releaseInput) outputsFor(job *model.WorkflowJob) map[string]map[string]string {
	if job.Parent == "" {
		return in.outputs
	}
	out := map[string]map[string]string{}
	for _, key := range job.Needs {
		if v, ok := in.outputs[key]; ok {
			out[job.ShortKey(key)] = v
		}
	}
	return out
}

func (s *WorkflowRunService) release(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob, in releaseInput) (status model.CIStatus, msg string, ready bool, err error) {
	if p := in.caller(job); p != nil && p.Status != model.CIStatusRunning {
		return "", "", false, nil
	}
	exprs, done := s.jobContext(ctx, run, repo, job, in)
	if !done {
		return "", "", false, nil
	}
	var cond *workflow.Expr
	if job.IfExpr != "" {
		if cond, err = workflow.ParseExpr(job.IfExpr); err != nil {
			return model.CIStatusFailure, "invalid if: " + err.Error(), true, nil
		}
	}
	size := 0
	for _, j := range outputJobs(job.Needs, in.jobs) {
		size += j.OutputBytes
	}
	if size > maxNeedsOutputBytes {
		return model.CIStatusFailure, fmt.Sprintf("the outputs of the jobs it needs are over %d MiB", maxNeedsOutputBytes>>20), true, nil
	}
	if cond.ReadsNeedsOutputs() {
		if err := in.load(ctx, job.Needs); err != nil {
			return "", "", false, err
		}
		exprs.NeedsOutputs = in.outputsFor(job)
	}
	ok, err := cond.Bool(exprs)
	switch {
	case err != nil:
		return model.CIStatusFailure, "if: " + err.Error(), true, nil
	case ok:
		return model.CIStatusQueued, "", true, nil
	}
	return model.CIStatusSkipped, "", true, nil
}

// NeedsOutputs holds what in.load has read so far.
func (s *WorkflowRunService) jobContext(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob, in releaseInput) (exprs workflow.Context, needsDone bool) {
	needs := map[string]string{}
	overall := "success"
	for _, key := range job.Needs {
		res, done := needResult(key, in.jobs)
		if !done {
			return workflow.Context{}, false
		}
		needs[job.ShortKey(key)] = res
		overall = worseNeed(overall, res)
	}
	inputs := run.Inputs
	if p := in.caller(job); p != nil {
		inputs = p.CallInputs
	}
	return workflow.Context{GitHub: s.githubContext(ctx, run, repo), Env: job.Env, Matrix: job.Matrix, Needs: needs,
		NeedsOutputs: in.outputsFor(job), Inputs: inputs, Status: overall, CompareBudget: in.compares}, true
}

// Several Jobs share a key when it is a matrix.
func needResult(key string, all []model.WorkflowJob) (result string, done bool) {
	result = string(model.CIStatusSkipped)
	for _, j := range all {
		if j.JobKey != key {
			continue
		}
		if !j.Status.Finished() {
			return "", false
		}
		switch {
		case j.Status == model.CIStatusFailure:
			result = string(model.CIStatusFailure)
		case j.Status == model.CIStatusCancelled && result != string(model.CIStatusFailure):
			result = string(model.CIStatusCancelled)
		case j.Status == model.CIStatusSuccess && result == string(model.CIStatusSkipped):
			result = string(model.CIStatusSuccess)
		}
	}
	return result, true
}

const maxNeedsOutputBytes = 8 << 20

type jobOutputReader interface {
	JobOutputs(ctx context.Context, ids []int64) (map[int64]map[string]string, error)
}

func needsOutputs(ctx context.Context, r jobOutputReader, needs []string, all []model.WorkflowJob) (map[string]map[string]string, error) {
	jobs := outputJobs(needs, all)
	if len(jobs) == 0 {
		return nil, nil
	}
	values, err := r.JobOutputs(ctx, jobIDs(jobs))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, j := range jobs {
		if out[j.JobKey] == nil {
			out[j.JobKey] = map[string]string{}
		}
		maps.Copy(out[j.JobKey], values[j.ID])
	}
	return out, nil
}

func outputJobs(needs []string, all []model.WorkflowJob) []model.WorkflowJob {
	var jobs []model.WorkflowJob
	for _, j := range all {
		if slices.Contains(needs, j.JobKey) && j.FinishedAt != nil && len(j.Outputs) > 0 {
			jobs = append(jobs, j)
		}
	}
	slices.SortFunc(jobs, func(a, b model.WorkflowJob) int {
		return cmp.Or(a.FinishedAt.Compare(*b.FinishedAt), cmp.Compare(a.ID, b.ID))
	})
	return jobs
}

func jobIDs(jobs []model.WorkflowJob) []int64 {
	ids := make([]int64, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	return ids
}

func worseNeed(a, b string) string {
	rank := map[string]int{"success": 0, "skipped": 1, "cancelled": 2, "failure": 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func (s *WorkflowRunService) githubContext(ctx context.Context, run *model.WorkflowRun, repo *model.Repository) map[string]string {
	actor := repo.OwnerName
	if run.TriggerUserID != nil {
		if u, err := s.users.GetByID(ctx, *run.TriggerUserID); err == nil {
			actor = u.Username
		}
	}
	refName := strings.TrimPrefix(strings.TrimPrefix(run.Ref, "refs/heads/"), "refs/tags/")
	return map[string]string{
		"sha": run.SHA, "ref": run.Ref, "ref_name": refName, "event_name": run.Event, "actor": actor,
		"repository": repo.OwnerName + "/" + repo.Name, "run_number": strconv.Itoa(run.Number),
		"server_url": strings.TrimRight(s.baseURL, "/"),
	}
}

func (s *WorkflowRunService) syncRunStatus(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, jobs []model.WorkflowJob) error {
	next := runStatusOf(jobs)
	if next == "" || next == run.Status {
		return nil
	}
	wasOpen := !run.Status.Finished()
	run.Status = next
	if err := tx.UpdateRunState(ctx, run.ID, next); err != nil {
		return err
	}
	if wasOpen && next.Finished() {
		s.notifyCompleted(tx, run)
	}
	return nil
}

func runStatusOf(jobs []model.WorkflowJob) model.CIStatus {
	if len(jobs) == 0 {
		return ""
	}
	var failed, cancelled, started, open, queued, held bool
	for _, j := range jobs {
		if j.Call != nil {
			failed = failed || j.Status == model.CIStatusFailure
			continue
		}
		switch j.Status {
		case model.CIStatusFailure:
			failed, started = true, true
		case model.CIStatusCancelled:
			cancelled = true
		case model.CIStatusSuccess:
			started = true
		case model.CIStatusRunning:
			return model.CIStatusRunning
		case model.CIStatusQueued:
			open, queued = true, true
		case model.CIStatusWaiting:
			open, held = true, held || j.AtGate()
		}
	}
	switch {
	case held && !queued:
		return model.CIStatusWaiting
	case open && started:
		return model.CIStatusRunning
	case open:
		return model.CIStatusQueued
	case failed:
		return model.CIStatusFailure
	case cancelled:
		return model.CIStatusCancelled
	}
	return model.CIStatusSuccess
}

func (s *WorkflowRunService) setJobStatus(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob, status model.CIStatus, msg string) error {
	if err := tx.SetJobStatus(ctx, job.ID, status, msg); err != nil {
		return err
	}
	job.Status, job.Message = status, msg
	if status.Finished() {
		now := time.Now()
		job.FinishedAt = &now
		stepStatus := model.CIStatusSkipped
		if status == model.CIStatusCancelled {
			stepStatus = model.CIStatusCancelled
		}
		if err := tx.FinishOpenSteps(ctx, job.ID, stepStatus); err != nil {
			return err
		}
	}
	return s.upsertJobStatus(ctx, tx, run, repo, job)
}

func (s *WorkflowRunService) upsertJobStatus(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob) error {
	// Its called Jobs have a status each, which say nothing when the call fails for a reason of its own. A re-run has to
	// take that status back.
	if job.Call != nil && !(job.Status == model.CIStatusFailure && job.Message != "") && !(run.Attempt > 1 && job.Status.Finished()) {
		return nil
	}
	creator, err := s.statusCreator(run, repo)
	if err != nil {
		return err
	}
	state, desc := commitStateOf(job.Status, run.AwaitsApproval())
	switch {
	case job.AtGate():
		desc = job.Message
	case job.Message != "":
		desc += ": " + job.Message
	}
	runID := run.ID
	return tx.UpsertStatus(ctx, &model.CommitStatus{
		RepoID: repo.ID, SHA: run.SHA, Context: job.StatusContext, State: state, Description: desc,
		TargetURL: s.runURL(repo, run), CreatorID: creator, RunID: &runID,
	})
}

// A cancelled Job is an error so a required check never passes by being cancelled; a skipped one passes, as on GitHub.
func commitStateOf(st model.CIStatus, awaitingApproval bool) (model.CommitStatusState, string) {
	switch st {
	case model.CIStatusSuccess:
		return model.CommitStatusSuccess, "Succeeded"
	case model.CIStatusSkipped:
		return model.CommitStatusSuccess, "Skipped"
	case model.CIStatusFailure:
		return model.CommitStatusFailure, "Failed"
	case model.CIStatusCancelled:
		return model.CommitStatusError, "Cancelled"
	case model.CIStatusRunning:
		return model.CommitStatusPending, "Running"
	}
	if awaitingApproval {
		return model.CommitStatusPending, "Approval required"
	}
	return model.CommitStatusPending, "Queued"
}

func (s *WorkflowRunService) runURL(repo *model.Repository, run *model.WorkflowRun) string {
	return fmt.Sprintf("%s/%s/%s/actions/runs/%d", strings.TrimRight(s.baseURL, "/"), repo.OwnerName, repo.Name, run.Number)
}

func (s *WorkflowRunService) statusCreator(run *model.WorkflowRun, repo *model.Repository) (int64, error) {
	switch {
	case run.TriggerUserID != nil:
		return *run.TriggerUserID, nil
	case repo.OwnerID != 0:
		return repo.OwnerID, nil
	case repo.CreatedBy != 0:
		return repo.CreatedBy, nil
	}
	return 0, fmt.Errorf("repo %d has no user to attribute workflow statuses to", repo.ID)
}

func (s *WorkflowRunService) cancelRun(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, by *int64, msg string) error {
	jobs, err := tx.CurrentJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	for i := range jobs {
		if jobs[i].Status.Finished() {
			continue
		}
		if err := s.setJobStatus(ctx, tx, run, repo, &jobs[i], model.CIStatusCancelled, msg); err != nil {
			return err
		}
	}
	if err := tx.SetRunCancelledBy(ctx, run.ID, by); err != nil {
		return err
	}
	wasOpen := !run.Status.Finished()
	run.Status = model.CIStatusCancelled
	if err := tx.UpdateRunState(ctx, run.ID, run.Status); err != nil {
		return err
	}
	if wasOpen {
		s.notifyCompleted(tx, run)
	}
	slog.Debug("workflow run cancelled", "run_id", run.ID, "reason", msg)
	return nil
}
