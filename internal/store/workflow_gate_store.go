package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// The lock keeps the environment from being deleted between this and the Job's reference to it. Reviewers is not filled.
func (t *WorkflowRunTx) LockEnvironment(ctx context.Context, repoID int64, name string) (*model.CIEnvironment, error) {
	return t.lockEnvironment(ctx, `e.repo_id = $1 AND LOWER(e.name) = LOWER($2)`, repoID, name)
}

func (t *WorkflowRunTx) LockEnvironmentByID(ctx context.Context, id int64) (*model.CIEnvironment, error) {
	return t.lockEnvironment(ctx, `e.id = $1`, id)
}

func (t *WorkflowRunTx) lockEnvironment(ctx context.Context, where string, args ...any) (*model.CIEnvironment, error) {
	e, err := scanEnvironment(t.q.QueryRowContext(ctx, `SELECT `+environmentColumns+` FROM ci_environments e WHERE `+where+` FOR KEY SHARE OF e`, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("environment of workflow job: %w", err)
	}
	return e, nil
}

func (t *WorkflowRunTx) EnterGate(ctx context.Context, jobID int64, env *model.CIEnvironment, at time.Time) error {
	if _, err := t.q.ExecContext(ctx, `UPDATE workflow_jobs SET environment_id = $2, environment = $3, gate_at = $4 WHERE id = $1`,
		jobID, env.ID, env.Name, at); err != nil {
		return fmt.Errorf("enter environment gate: %w", err)
	}
	return nil
}

func (t *WorkflowRunTx) SetJobMessage(ctx context.Context, jobID int64, message string) error {
	if _, err := t.q.ExecContext(ctx, `UPDATE workflow_jobs SET message = $2 WHERE id = $1`, jobID, message); err != nil {
		return fmt.Errorf("set workflow job message: %w", err)
	}
	return nil
}

const reviewColumns = `v.id, v.run_id, v.attempt, v.environment_id, v.environment, v.user_id, COALESCE(u.username, ''), v.decision, v.comment, v.created_at`

func (q workflowQ) DeploymentReviews(ctx context.Context, runIDs []int64) ([]model.DeploymentReview, error) {
	rows, err := q.q.QueryContext(ctx,
		`SELECT `+reviewColumns+` FROM workflow_deployment_reviews v LEFT JOIN users u ON u.id = v.user_id WHERE v.run_id = ANY($1) ORDER BY v.id`, runIDs)
	if err != nil {
		return nil, fmt.Errorf("deployment reviews: %w", err)
	}
	defer rows.Close()
	var out []model.DeploymentReview
	for rows.Next() {
		var v model.DeploymentReview
		if err := rows.Scan(&v.ID, &v.RunID, &v.Attempt, &v.EnvironmentID, &v.Environment, &v.UserID, &v.Username, &v.Decision, &v.Comment, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (t *WorkflowRunTx) InsertDeploymentReview(ctx context.Context, v *model.DeploymentReview) error {
	if _, err := t.q.ExecContext(ctx,
		`INSERT INTO workflow_deployment_reviews (run_id, attempt, environment_id, environment, user_id, decision, comment, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		v.RunID, v.Attempt, v.EnvironmentID, v.Environment, v.UserID, v.Decision, v.Comment, v.CreatedAt); err != nil {
		return fmt.Errorf("insert deployment review: %w", err)
	}
	return nil
}

// The Runs whose waiting Jobs a newer Run replaces, never a re-run, which is somebody's rollback. Newest first is the
// order everything locks Runs in.
func (t *WorkflowRunTx) OlderRunsAtGate(ctx context.Context, run *model.WorkflowRun, envID int64) ([]model.WorkflowRun, error) {
	return t.queryRuns(ctx,
		`WHERE repo_id = $1 AND workflow_path = $2 AND ref = $3 AND pull_request_id IS NOT DISTINCT FROM $4 AND number < $5 AND attempt = 1
		   AND event <> 'workflow_dispatch' AND (event = 'schedule') = $6 AND status NOT IN ('success', 'failure', 'cancelled')
		   AND EXISTS (SELECT 1 FROM workflow_jobs j WHERE j.run_id = workflow_runs.id AND j.environment_id = $7
		                 AND j.gate_at IS NOT NULL AND j.status = 'waiting')
		 ORDER BY id DESC`,
		run.RepoID, run.WorkflowPath, run.Ref, run.PullRequestID, run.Number, run.Event == model.RunEventSchedule, envID)
}

// The number of a newer Run that has reached the environment and was not refused there, or 0.
func (t *WorkflowRunTx) NewerRunAtGate(ctx context.Context, run *model.WorkflowRun, envID int64) (int, error) {
	var n int
	err := t.q.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(r.number), 0) FROM workflow_runs r JOIN workflow_jobs j ON j.run_id = r.id
		  WHERE r.repo_id = $1 AND r.workflow_path = $2 AND r.ref = $3 AND r.pull_request_id IS NOT DISTINCT FROM $4 AND r.number > $5
		    AND r.event <> 'workflow_dispatch' AND (r.event = 'schedule') = $6
		    AND j.environment_id = $7 AND j.gate_at IS NOT NULL AND j.status IN ('waiting', 'queued', 'running', 'success')`,
		run.RepoID, run.WorkflowPath, run.Ref, run.PullRequestID, run.Number, run.Event == model.RunEventSchedule, envID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("newer run at environment gate: %w", err)
	}
	return n, nil
}

// Queued Jobs too, which have passed the gate and have not started.
func (q workflowQ) RunsAtGate(ctx context.Context, envID int64) ([]int64, error) {
	return q.runIDs(ctx, `SELECT DISTINCT run_id FROM workflow_jobs WHERE environment_id = $1 AND gate_at IS NOT NULL AND status IN ('waiting', 'queued')
	                       ORDER BY run_id`, envID)
}

// Runs with a Job whose timer has run out, whose review nobody gave by expired or was not asked for yet, or whose
// environment was deleted.
func (q workflowQ) RunsDueAtGate(ctx context.Context, now, expired time.Time, limit int) ([]int64, error) {
	return q.runIDs(ctx,
		`SELECT DISTINCT j.run_id FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id JOIN repositories p ON p.id = r.repo_id
		   LEFT JOIN ci_environments e ON e.id = j.environment_id
		   LEFT JOIN workflow_deployment_reviews v ON v.run_id = j.run_id AND v.attempt = j.attempt AND v.environment_id = j.environment_id
		  WHERE j.gate_at IS NOT NULL AND j.status IN ('waiting', 'queued') AND p.deleted_at IS NULL
		    AND (e.id IS NULL
		         OR j.status = 'waiting' AND p.ci_enabled AND NOT p.is_archived
		            AND (v.id IS NULL AND e.require_review AND (j.gate_at <= $2 OR j.message NOT LIKE '`+model.ReviewMessage+`%')
		                 OR (v.id IS NOT NULL OR NOT e.require_review) AND j.gate_at + make_interval(mins => e.wait_minutes) <= $1))
		  ORDER BY j.run_id LIMIT $3`, now, expired, limit)
}

func (q workflowQ) runIDs(ctx context.Context, query string, args ...any) ([]int64, error) {
	rows, err := q.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow runs at a gate: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Nil while another instance holds the Run.
func (t *WorkflowRunTx) TryLockRun(ctx context.Context, id int64) (*model.WorkflowRun, error) {
	run, err := t.getRun(ctx, `WHERE id = $1 FOR UPDATE SKIP LOCKED`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return run, err
}

func (t *WorkflowRunTx) SetStarters(ctx context.Context, runID int64, starters []int64) error {
	enc, err := json.Marshal(nonNilSlice(starters))
	if err != nil {
		return fmt.Errorf("encode workflow run starters: %w", err)
	}
	if _, err := t.q.ExecContext(ctx, `UPDATE workflow_runs SET starters = $2 WHERE id = $1`, runID, enc); err != nil {
		return fmt.Errorf("set workflow run starters: %w", err)
	}
	return nil
}
