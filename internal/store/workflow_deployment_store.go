package store

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// By name and not by environment_id, so the history outlives the environment.
func (q workflowQ) ListDeployments(ctx context.Context, repoID int64, sight PullSight, environment string, limit, offset int) ([]model.WorkflowJob, bool, error) {
	jobs, err := q.queryJobs(ctx,
		`WHERE j.gate_at IS NOT NULL AND LOWER(j.environment) = LOWER($2) AND j.run_id IN (SELECT r.id FROM workflow_runs r WHERE r.repo_id = $1 AND `+runSeenBy("r", "$5")+`)
		 ORDER BY j.gate_at DESC, j.id DESC LIMIT $3 OFFSET $4`, repoID, environment, limit+1, offset, sight.arg())
	if err != nil || len(jobs) <= limit {
		return jobs, false, err
	}
	return jobs[:limit], true, nil
}

// The last Job that succeeded in each environment of the repository, however many failed since.
func (q workflowQ) LiveDeployments(ctx context.Context, repoID int64, sight PullSight) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx,
		`WHERE j.id IN (SELECT DISTINCT ON (LOWER(d.environment)) d.id FROM workflow_jobs d JOIN workflow_runs r ON r.id = d.run_id
		   WHERE r.repo_id = $1 AND `+runSeenBy("r", "$2")+` AND d.gate_at IS NOT NULL AND d.status = 'success' ORDER BY LOWER(d.environment), d.finished_at DESC, d.id DESC)`, repoID, sight.arg())
}

// One that has not finished comes before a later one that has.
func (q workflowQ) LatestDeployments(ctx context.Context, repoID int64, sight PullSight) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx,
		`WHERE j.id IN (SELECT DISTINCT ON (LOWER(d.environment)) d.id FROM workflow_jobs d JOIN workflow_runs r ON r.id = d.run_id
		   WHERE r.repo_id = $1 AND `+runSeenBy("r", "$2")+` AND d.gate_at IS NOT NULL
		   ORDER BY LOWER(d.environment), d.status IN ('waiting', 'queued', 'running') DESC, d.gate_at DESC, d.id DESC)`, repoID, sight.arg())
}
