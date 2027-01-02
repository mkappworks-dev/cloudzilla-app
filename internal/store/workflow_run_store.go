package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type workflowDB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type workflowQ struct{ q workflowDB }

type WorkflowRunStore struct {
	workflowQ
	db txConn
}

func NewWorkflowRunStore(db *sql.DB) *WorkflowRunStore {
	return &WorkflowRunStore{workflowQ: workflowQ{txConn{db}}, db: txConn{db}}
}

type WorkflowRunTx struct {
	workflowQ
	afterCommit []func()
}

func (t *WorkflowRunTx) AfterCommit(fn func()) { t.afterCommit = append(t.afterCommit, fn) }

// fn must use its own ctx, which puts every store with a txConn on this transaction.
func (s *WorkflowRunStore) InTx(ctx context.Context, fn func(ctx context.Context, tx *WorkflowRunTx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("workflow tx begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	wtx := &WorkflowRunTx{workflowQ: workflowQ{tx}}
	txCtx, open := withTx(ctx, tx)
	defer open.tx.Store(nil)
	if err := fn(txCtx, wtx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	open.tx.Store(nil)
	for _, f := range wtx.afterCommit {
		f()
	}
	return nil
}

func (t *WorkflowRunTx) UpsertStatus(ctx context.Context, cs *model.CommitStatus) error {
	return upsertCommitStatus(ctx, t.q, cs)
}

// A context that already holds a result keeps it.
func (t *WorkflowRunTx) InsertStatusIfAbsent(ctx context.Context, cs *model.CommitStatus) error {
	_, err := t.q.ExecContext(ctx,
		`INSERT INTO commit_statuses (repo_id, sha, context, state, target_url, description, creator_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (repo_id, sha, context) DO NOTHING`,
		cs.RepoID, cs.SHA, cs.Context, cs.State, cs.TargetURL, cs.Description, cs.CreatorID)
	if err != nil {
		return fmt.Errorf("commit status insert: %w", err)
	}
	return nil
}

// The row lock serialises concurrent creators until commit.
func (t *WorkflowRunTx) NextNumber(ctx context.Context, repoID int64) (int, error) {
	var n int
	err := t.q.QueryRowContext(ctx,
		`INSERT INTO workflow_run_counters (repo_id, last_number) VALUES ($1, 1)
		 ON CONFLICT (repo_id) DO UPDATE SET last_number = workflow_run_counters.last_number + 1
		 RETURNING last_number`, repoID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("workflow run number: %w", err)
	}
	return n, nil
}

func (t *WorkflowRunTx) ScheduledRunSince(ctx context.Context, repoID int64, path string, since time.Time) (bool, error) {
	var found bool
	err := t.q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM workflow_runs
		 WHERE repo_id = $1 AND workflow_path = $2 AND event = 'schedule' AND created_at > $3)`, repoID, path, since).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("last scheduled run: %w", err)
	}
	return found, nil
}

// The row lock keeps scheduling and cancelling the Run from interleaving.
func (t *WorkflowRunTx) LockRun(ctx context.Context, id int64) (*model.WorkflowRun, error) {
	return t.getRun(ctx, `WHERE id = $1 FOR UPDATE`, id)
}

func (q workflowQ) RepoCIEnabled(ctx context.Context, repoID int64) (bool, error) {
	var on bool
	err := q.q.QueryRowContext(ctx, `SELECT ci_enabled FROM repositories WHERE id = $1`, repoID).Scan(&on)
	if err != nil {
		return false, fmt.Errorf("repo ci_enabled: %w", err)
	}
	return on, nil
}

func (q workflowQ) SetRepoCIEnabled(ctx context.Context, repoID int64, on bool) error {
	_, err := q.q.ExecContext(ctx, `UPDATE repositories SET ci_enabled = $2 WHERE id = $1`, repoID, on)
	if err != nil {
		return fmt.Errorf("set repo ci_enabled: %w", err)
	}
	return nil
}

func (q workflowQ) SharesSources(ctx context.Context, repoID int64) (bool, error) {
	var on bool
	err := q.q.QueryRowContext(ctx, `SELECT share_ci_sources FROM repositories WHERE id = $1`, repoID).Scan(&on)
	if err != nil {
		return false, fmt.Errorf("repo share_ci_sources: %w", err)
	}
	return on, nil
}

func (q workflowQ) SetSharesSources(ctx context.Context, repoID int64, on bool) error {
	_, err := q.q.ExecContext(ctx, `UPDATE repositories SET share_ci_sources = $2 WHERE id = $1`, repoID, on)
	if err != nil {
		return fmt.Errorf("set repo share_ci_sources: %w", err)
	}
	return nil
}

const runColumns = `id, repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, pull_request_id,
	attempt, status, no_secrets, concurrency_group, cancel_in_progress, trigger_user_id, cancelled_by, error,
	created_at, started_at, finished_at, inputs, starters, fetching_since, ` + runLists

const runLists = `(SELECT COALESCE(jsonb_agg(DISTINCT l.id), '[]') FROM (
	    SELECT workflow_runs.list_id
	    UNION ALL
	    SELECT unnest(ARRAY[lp.head_list_id, lp.base_list_id]) FROM pull_requests lp WHERE lp.id = workflow_runs.pull_request_id
	) l (id) WHERE l.id IS NOT NULL)`

// runSeenBy is RefView.SeesRun for the PullSight.arg in placeholder n.
func runSeenBy(r, n string) string {
	return `(` + n + `::bigint[] IS NULL OR ((` + r + `.list_id IS NULL OR ` + r + `.list_id = ANY(` + n + `::bigint[]))
		AND NOT EXISTS (SELECT 1 FROM pull_requests hp WHERE hp.id = ` + r + `.pull_request_id AND NOT ` + seenBy("hp", n) + `)))`
}

// runVisibleTo is runSeenBy for a user of any repository.
func runVisibleTo(r, u string) string {
	return `(` + listsOpenTo(r+".repo_id", u, r+".list_id") + `
		AND NOT EXISTS (SELECT 1 FROM pull_requests hp WHERE hp.id = ` + r + `.pull_request_id AND NOT ` + pullVisibleTo("hp", u) + `))`
}

func scanRun(sc interface{ Scan(...any) error }) (*model.WorkflowRun, error) {
	var r model.WorkflowRun
	var inputs, starters, lists []byte
	err := sc.Scan(&r.ID, &r.RepoID, &r.Number, &r.WorkflowPath, &r.WorkflowName, &r.WorkflowContent, &r.Event, &r.Ref,
		&r.SHA, &r.PullRequestID, &r.Attempt, &r.Status, &r.NoSecrets, &r.ConcurrencyGrp, &r.CancelInProg,
		&r.TriggerUserID, &r.CancelledBy, &r.Error, &r.CreatedAt, &r.StartedAt, &r.FinishedAt, &inputs, &starters, &r.FetchingSince, &lists)
	if err == nil {
		err = json.Unmarshal(starters, &r.Starters)
	}
	if err == nil {
		err = json.Unmarshal(lists, &r.Lists)
	}
	if err == nil && inputs != nil {
		err = json.Unmarshal(inputs, &r.Inputs)
	}
	return &r, err
}

func (q workflowQ) getRun(ctx context.Context, where string, args ...any) (*model.WorkflowRun, error) {
	r, err := scanRun(q.q.QueryRowContext(ctx, `SELECT `+runColumns+` FROM workflow_runs `+where, args...))
	if err != nil {
		return nil, fmt.Errorf("workflow run: %w", err)
	}
	return r, nil
}

func (q workflowQ) GetRun(ctx context.Context, id int64) (*model.WorkflowRun, error) {
	return q.getRun(ctx, `WHERE id = $1`, id)
}

func (q workflowQ) GetRunByNumber(ctx context.Context, repoID int64, number int) (*model.WorkflowRun, error) {
	return q.getRun(ctx, `WHERE repo_id = $1 AND number = $2`, repoID, number)
}

func (q workflowQ) queryRuns(ctx context.Context, where string, args ...any) ([]model.WorkflowRun, error) {
	rows, err := q.q.QueryContext(ctx, `SELECT `+runColumns+` FROM workflow_runs `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow runs: %w", err)
	}
	defer rows.Close()
	var out []model.WorkflowRun
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (q workflowQ) ListRuns(ctx context.Context, repoID int64, limit int) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx, `WHERE repo_id = $1 ORDER BY number DESC LIMIT $2`, repoID, limit)
}

func (q workflowQ) ListRunsFiltered(ctx context.Context, repoID int64, sight PullSight, f model.RunFilter, limit, offset int) ([]model.WorkflowRun, bool, error) {
	where := `WHERE repo_id = $1 AND ` + runSeenBy("workflow_runs", "$2")
	args := []any{repoID, sight.arg()}
	add := func(cond string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND "+cond, len(args))
	}
	if f.WorkflowPath != "" {
		add("workflow_path = $%d", f.WorkflowPath)
	}
	if f.Branch != "" {
		args = append(args, "refs/heads/"+f.Branch, "refs/tags/"+f.Branch)
		where += fmt.Sprintf(" AND ref IN ($%d, $%d)", len(args)-1, len(args))
	}
	if f.Status != "" {
		add("status = $%d", string(f.Status))
	}
	switch f.Event {
	case "":
	case "manual":
		add("event = $%d", model.RunEventDispatch)
	default:
		add("event = $%d", f.Event)
	}
	args = append(args, limit+1, offset)
	runs, err := q.queryRuns(ctx, where+fmt.Sprintf(` ORDER BY number DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, false, err
	}
	more := len(runs) > limit
	if more {
		runs = runs[:limit]
	}
	return runs, more, nil
}

func (q workflowQ) RunFacets(ctx context.Context, repoID int64, sight PullSight) (model.RunFacets, error) {
	var out model.RunFacets
	rows, err := q.q.QueryContext(ctx, `SELECT DISTINCT ON (workflow_path) workflow_path, workflow_name FROM workflow_runs
		WHERE repo_id = $1 AND `+runSeenBy("workflow_runs", "$2")+` ORDER BY workflow_path, number DESC`, repoID, sight.arg())
	if err != nil {
		return out, fmt.Errorf("run facets: %w", err)
	}
	for rows.Next() {
		var w model.RunWorkflow
		if err := rows.Scan(&w.Path, &w.Name); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Workflows = append(out.Workflows, w)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, fmt.Errorf("run facets: %w", err)
	}
	_ = rows.Close()
	rows, err = q.q.QueryContext(ctx, `SELECT DISTINCT ref FROM workflow_runs WHERE repo_id = $1 AND event <> 'merge_group' AND `+runSeenBy("workflow_runs", "$2")+` ORDER BY ref`, repoID, sight.arg())
	if err != nil {
		return out, fmt.Errorf("run facets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return out, err
		}
		out.Branches = append(out.Branches, strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/"))
	}
	return out, rows.Err()
}

func (q workflowQ) ActionsVisible(ctx context.Context, repoID int64) (bool, error) {
	var ok bool
	err := q.q.QueryRowContext(ctx, `SELECT ci_enabled OR EXISTS (SELECT 1 FROM workflow_runs WHERE repo_id = $1) FROM repositories WHERE id = $1`,
		repoID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("actions visible: %w", err)
	}
	return ok, nil
}

func (q workflowQ) ListRunsBySHA(ctx context.Context, repoID int64, sha string) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx, `WHERE repo_id = $1 AND sha = $2 ORDER BY number`, repoID, sha)
}

func (q workflowQ) ListRunsByIDs(ctx context.Context, repoID int64, sight PullSight, ids []int64) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx, `WHERE repo_id = $1 AND id = ANY($2) AND `+runSeenBy("workflow_runs", "$3")+` ORDER BY number DESC`, repoID, ids, sight.arg())
}

func (q workflowQ) OpenRunsInGroup(ctx context.Context, repoID int64, group string, except int64) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx,
		`WHERE repo_id = $1 AND concurrency_group = $2 AND id <> $3
		   AND (status IN ('queued', 'running') OR status = 'waiting' AND NOT no_secrets) ORDER BY id`,
		repoID, group, except)
}

// QueuedRunsFor returns the queued Runs that run replaces. Scheduled Runs and the others never replace each other: a Job
// limited to one event would not run at all.
func (q workflowQ) QueuedRunsFor(ctx context.Context, run *model.WorkflowRun) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx,
		`WHERE repo_id = $1 AND workflow_path = $2 AND ref = $3 AND pull_request_id IS NOT DISTINCT FROM $4
		   AND id <> $5 AND status = 'queued' AND (event = 'schedule') = $6 ORDER BY id`,
		run.RepoID, run.WorkflowPath, run.Ref, run.PullRequestID, run.ID, run.Event == model.RunEventSchedule)
}

// QueuedRuns leaves out a merge queue's: cancelling one to make room would fail its pull request.
func (q workflowQ) QueuedRuns(ctx context.Context, repoID int64) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx, `WHERE repo_id = $1 AND status = 'queued' AND event <> 'merge_group' ORDER BY id`, repoID)
}

func (q workflowQ) OpenQueueRuns(ctx context.Context, repoID int64, ref string) ([]model.WorkflowRun, error) {
	return q.queryRuns(ctx, `WHERE repo_id = $1 AND ref = $2 AND event = 'merge_group' AND status IN ('waiting', 'queued', 'running') ORDER BY id`, repoID, ref)
}

// InsertRun fills r.Lists. wasPrivate says that the branch was private when it moved, for one that is deleted by now.
func (q workflowQ) InsertRun(ctx context.Context, r *model.WorkflowRun, wasPrivate bool) error {
	var inputs []byte
	if len(r.Inputs) > 0 {
		var err error
		if inputs, err = json.Marshal(r.Inputs); err != nil {
			return fmt.Errorf("encode workflow run inputs: %w", err)
		}
	}
	starters, err := json.Marshal(nonNilSlice(r.Starters))
	if err != nil {
		return fmt.Errorf("encode workflow run starters: %w", err)
	}
	var lists []byte
	err = q.q.QueryRowContext(ctx,
		`INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha,
		     pull_request_id, attempt, status, no_secrets, concurrency_group, cancel_in_progress, trigger_user_id, error,
		     inputs, starters, finished_at, list_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18,
		     CASE WHEN $11 IN ('success', 'failure', 'cancelled') THEN NOW() END,
		     CASE WHEN $9::bigint IS NULL THEN (
		         SELECT b.list_id FROM private_branches b
		         WHERE b.repo_id = $1 AND 'refs/heads/' || b.name = $7 AND (b.deleted_at IS NULL OR $19)
		         ORDER BY b.deleted_at DESC NULLS FIRST LIMIT 1) END)
		 RETURNING id, created_at, finished_at, `+runLists,
		r.RepoID, r.Number, r.WorkflowPath, r.WorkflowName, r.WorkflowContent, r.Event, r.Ref, r.SHA, r.PullRequestID,
		r.Attempt, r.Status, r.NoSecrets, r.ConcurrencyGrp, r.CancelInProg, r.TriggerUserID, r.Error, inputs, starters, wasPrivate,
	).Scan(&r.ID, &r.CreatedAt, &r.FinishedAt, &lists)
	if err == nil {
		err = json.Unmarshal(lists, &r.Lists)
	}
	if err != nil {
		return fmt.Errorf("insert workflow run: %w", err)
	}
	return nil
}

func (q workflowQ) UpdateRunState(ctx context.Context, id int64, status model.CIStatus) error {
	_, err := q.q.ExecContext(ctx,
		`UPDATE workflow_runs SET status = $2,
		     started_at = CASE WHEN $2 IN ('running', 'success', 'failure') AND started_at IS NULL THEN NOW() ELSE started_at END,
		     finished_at = CASE WHEN $2 IN ('success', 'failure', 'cancelled') THEN COALESCE(finished_at, NOW()) ELSE NULL END
		 WHERE id = $1`, id, status)
	if err != nil {
		return fmt.Errorf("update workflow run state: %w", err)
	}
	return nil
}

func (q workflowQ) SetRunCancelledBy(ctx context.Context, id int64, userID *int64) error {
	_, err := q.q.ExecContext(ctx, `UPDATE workflow_runs SET cancelled_by = $2 WHERE id = $1`, id, userID)
	if err != nil {
		return fmt.Errorf("set run cancelled_by: %w", err)
	}
	return nil
}

func (q workflowQ) BumpAttempt(ctx context.Context, id int64) (int, error) {
	var attempt int
	err := q.q.QueryRowContext(ctx,
		`UPDATE workflow_runs SET attempt = attempt + 1, finished_at = NULL, cancelled_by = NULL WHERE id = $1
		 RETURNING attempt`, id).Scan(&attempt)
	if err != nil {
		return 0, fmt.Errorf("bump run attempt: %w", err)
	}
	return attempt, nil
}

func (q workflowQ) ApproveRun(ctx context.Context, id int64) (bool, error) {
	res, err := q.q.ExecContext(ctx, `UPDATE workflow_runs SET status = 'queued' WHERE id = $1 AND status = 'waiting' AND no_secrets`, id)
	if err != nil {
		return false, fmt.Errorf("approve workflow run: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

const jobColumns = `id, run_id, attempt, job_key, name, status_context, matrix, needs, if_expr, runs_on, container, env,
	artifacts, timeout_minutes, status, message, runner_id, lease_until, heartbeat_at, created_at, queued_at, started_at,
	finished_at, fail_fast, permissions, runner_protocol, services, outputs, caches, output_bytes,
	environment_expr, environment_url_expr, environment, environment_url, environment_id, gate_at, frames, actions,
	call, call_inputs, parent, secret_names, cache_namespace, workflows`

func scanJob(sc interface{ Scan(...any) error }) (*model.WorkflowJob, error) {
	var j model.WorkflowJob
	var matrix, needs, runsOn, env, artifacts, permissions, services, outputs, caches, frames, actions, call, callInputs, secretNames, workflows []byte
	err := sc.Scan(&j.ID, &j.RunID, &j.Attempt, &j.JobKey, &j.Name, &j.StatusContext, &matrix, &needs, &j.IfExpr, &runsOn,
		&j.Container, &env, &artifacts, &j.TimeoutMins, &j.Status, &j.Message, &j.RunnerID, &j.LeaseUntil,
		&j.HeartbeatAt, &j.CreatedAt, &j.QueuedAt, &j.StartedAt, &j.FinishedAt, &j.FailFast, &permissions, &j.RunnerProtocol, &services, &outputs, &caches, &j.OutputBytes,
		&j.EnvironmentExpr, &j.EnvironmentURLExpr, &j.Environment, &j.EnvironmentURL, &j.EnvironmentID, &j.GateAt, &frames, &actions,
		&call, &callInputs, &j.Parent, &secretNames, &j.CacheNamespace, &workflows)
	if err != nil {
		return nil, err
	}
	for _, f := range []struct {
		raw []byte
		to  any
	}{{matrix, &j.Matrix}, {needs, &j.Needs}, {runsOn, &j.RunsOn}, {env, &j.Env}, {artifacts, &j.Artifacts}, {permissions, &j.Permissions},
		{services, &j.Services}, {outputs, &j.Outputs}, {caches, &j.Caches}, {frames, &j.Frames}, {actions, &j.Actions}, {call, &j.Call}, {callInputs, &j.CallInputs},
		{secretNames, &j.SecretNames}, {workflows, &j.Workflows}} {
		if f.raw == nil {
			continue
		}
		if err := json.Unmarshal(f.raw, f.to); err != nil {
			return nil, fmt.Errorf("decode workflow job json: %w", err)
		}
	}
	return &j, nil
}

func (q workflowQ) InsertJob(ctx context.Context, j *model.WorkflowJob) error {
	enc := map[string][]byte{}
	for k, v := range map[string]any{"matrix": nonNilMap(j.Matrix), "needs": nonNilSlice(j.Needs), "runs_on": nonNilSlice(j.RunsOn),
		"env": nonNilMap(j.Env), "artifacts": nonNilSlice(j.Artifacts), "services": nonNilSlice(j.Services), "permissions": nonNilMap(j.Permissions),
		"outputs": nonNilMap(j.Outputs), "caches": nonNilSlice(j.Caches),
		"frames": nonNilSlice(j.Frames), "actions": nonNilSlice(j.Actions), "workflows": nonNilSlice(j.Workflows)} {
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode workflow job %s: %w", k, err)
		}
		enc[k] = b
	}
	if j.Call != nil {
		b, err := json.Marshal(j.Call)
		if err != nil {
			return fmt.Errorf("encode workflow job call: %w", err)
		}
		enc["call"] = b
	}
	if j.SecretNames != nil {
		b, err := json.Marshal(j.SecretNames)
		if err != nil {
			return fmt.Errorf("encode workflow job secret names: %w", err)
		}
		enc["secret_names"] = b
	}
	err := q.q.QueryRowContext(ctx,
		`INSERT INTO workflow_jobs (run_id, attempt, job_key, name, status_context, matrix, needs, if_expr, runs_on,
		     container, env, artifacts, timeout_minutes, status, message, fail_fast, permissions, runner_protocol, services,
		     outputs, caches, environment_expr, environment_url_expr, frames, actions,
		     call, parent, secret_names, cache_namespace, workflows)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30)
		 RETURNING id, created_at`,
		j.RunID, j.Attempt, j.JobKey, j.Name, j.StatusContext, enc["matrix"], enc["needs"], j.IfExpr, enc["runs_on"],
		j.Container, enc["env"], enc["artifacts"], j.TimeoutMins, j.Status, j.Message, j.FailFast, enc["permissions"],
		j.RunnerProtocol, enc["services"], enc["outputs"], enc["caches"], j.EnvironmentExpr, j.EnvironmentURLExpr, enc["frames"], enc["actions"],
		enc["call"], j.Parent, enc["secret_names"], j.CacheNamespace, enc["workflows"],
	).Scan(&j.ID, &j.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert workflow job: %w", err)
	}
	return nil
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (q workflowQ) InsertStep(ctx context.Context, s *model.WorkflowStep) error {
	env, err := json.Marshal(nonNilMap(s.Env))
	if err != nil {
		return fmt.Errorf("encode workflow step env: %w", err)
	}
	err = q.q.QueryRowContext(ctx,
		`INSERT INTO workflow_steps (job_id, position, name, run, shell, working_directory, env, if_expr, timeout_minutes, status, step_id, frame)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
		s.JobID, s.Position, s.Name, s.Run, s.Shell, s.WorkingDir, env, s.IfExpr, s.TimeoutMin, s.Status, s.StepID, s.Frame,
	).Scan(&s.ID)
	if err != nil {
		return fmt.Errorf("insert workflow step: %w", err)
	}
	return nil
}

func (q workflowQ) queryJobs(ctx context.Context, where string, args ...any) ([]model.WorkflowJob, error) {
	rows, err := q.q.QueryContext(ctx, `SELECT `+jobColumns+` FROM workflow_jobs j `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow jobs: %w", err)
	}
	defer rows.Close()
	var out []model.WorkflowJob
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (q workflowQ) CurrentJobs(ctx context.Context, runID int64) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx,
		`WHERE run_id = $1 AND attempt = (SELECT MAX(attempt) FROM workflow_jobs WHERE run_id = j.run_id AND name = j.name)
		 ORDER BY id`, runID)
}

func (q workflowQ) AllJobs(ctx context.Context, runID int64) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx, `WHERE run_id = $1 ORDER BY attempt, id`, runID)
}

func (q workflowQ) GetJob(ctx context.Context, id int64) (*model.WorkflowJob, error) {
	jobs, err := q.queryJobs(ctx, `WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, sql.ErrNoRows
	}
	return &jobs[0], nil
}

func (q workflowQ) JobSteps(ctx context.Context, jobID int64) ([]model.WorkflowStep, error) {
	rows, err := q.q.QueryContext(ctx,
		`SELECT id, job_id, position, name, run, shell, working_directory, env, if_expr, timeout_minutes, status,
		        started_at, finished_at, log_first_line, log_last_line, step_id, frame
		 FROM workflow_steps WHERE job_id = $1 ORDER BY position`, jobID)
	if err != nil {
		return nil, fmt.Errorf("workflow steps: %w", err)
	}
	defer rows.Close()
	var out []model.WorkflowStep
	for rows.Next() {
		var s model.WorkflowStep
		var env []byte
		if err := rows.Scan(&s.ID, &s.JobID, &s.Position, &s.Name, &s.Run, &s.Shell, &s.WorkingDir, &env, &s.IfExpr,
			&s.TimeoutMin, &s.Status, &s.StartedAt, &s.FinishedAt, &s.FirstLine, &s.LastLine, &s.StepID, &s.Frame); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(env, &s.Env); err != nil {
			return nil, fmt.Errorf("decode workflow step env: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (q workflowQ) SetJobStatus(ctx context.Context, id int64, status model.CIStatus, message string) error {
	_, err := q.q.ExecContext(ctx,
		`UPDATE workflow_jobs SET status = $2, message = $3,
		     queued_at = CASE WHEN $2 = 'queued' THEN NOW() ELSE queued_at END,
		     finished_at = CASE WHEN $2 IN ('success', 'failure', 'cancelled', 'skipped') THEN NOW() ELSE finished_at END
		 WHERE id = $1`, id, status, message)
	if err != nil {
		return fmt.Errorf("set workflow job status: %w", err)
	}
	return nil
}

// StartCall marks a calling Job as running. It has no lease, so the sweep for lost runners leaves it alone.
func (q workflowQ) StartCall(ctx context.Context, id int64, inputs map[string]any) error {
	enc, err := json.Marshal(inputs)
	if err != nil {
		return fmt.Errorf("encode workflow call inputs: %w", err)
	}
	if _, err := q.q.ExecContext(ctx, `UPDATE workflow_jobs SET status = 'running', started_at = NOW(), call_inputs = $2 WHERE id = $1`, id, enc); err != nil {
		return fmt.Errorf("start workflow call: %w", err)
	}
	return nil
}

func (q workflowQ) SetJobEnvironmentURL(ctx context.Context, id int64, url string) error {
	if _, err := q.q.ExecContext(ctx, `UPDATE workflow_jobs SET environment_url = $2 WHERE id = $1`, id, url); err != nil {
		return fmt.Errorf("set workflow job environment url: %w", err)
	}
	return nil
}

func (q workflowQ) SetJobOutputs(ctx context.Context, id int64, outputs map[string]string) error {
	enc, err := json.Marshal(nonNilMap(outputs))
	if err != nil {
		return fmt.Errorf("encode workflow job outputs: %w", err)
	}
	size := 0
	for k, v := range outputs {
		size += len(k) + len(v)
	}
	if _, err := q.q.ExecContext(ctx, `UPDATE workflow_jobs SET output_values = $2, output_bytes = $3 WHERE id = $1`, id, enc, size); err != nil {
		return fmt.Errorf("set workflow job outputs: %w", err)
	}
	return nil
}

func (q workflowQ) JobOutputs(ctx context.Context, ids []int64) (map[int64]map[string]string, error) {
	out := map[int64]map[string]string{}
	rows, err := q.q.QueryContext(ctx, `SELECT id, output_values FROM workflow_jobs WHERE id = ANY($1) AND output_values <> '{}'`, ids)
	if err != nil {
		return nil, fmt.Errorf("workflow job outputs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var enc []byte
		if err := rows.Scan(&id, &enc); err != nil {
			return nil, err
		}
		values := map[string]string{}
		if err := json.Unmarshal(enc, &values); err != nil {
			return nil, fmt.Errorf("decode workflow job outputs: %w", err)
		}
		out[id] = values
	}
	return out, rows.Err()
}

func (q workflowQ) FinishOpenSteps(ctx context.Context, jobID int64, status model.CIStatus) error {
	_, err := q.q.ExecContext(ctx,
		`UPDATE workflow_steps SET status = $2, finished_at = NOW() WHERE job_id = $1 AND status IN ('queued', 'running')`,
		jobID, status)
	if err != nil {
		return fmt.Errorf("finish workflow steps: %w", err)
	}
	return nil
}

// A Job of a Run that is not running yet is skipped while the repo already has maxRunning Runs running. A Job whose
// environment is gone is left to SweepGates: it must not run with the repository's secrets of the same names. One with secrets
// for a pull request whose head isn't a branch name is never given out, whatever queued it.
func (q workflowQ) ClaimQueuedJob(ctx context.Context, c model.JobClaim, lease time.Duration, maxRunning int) (*model.WorkflowJob, error) {
	have, err := json.Marshal(nonNilSlice(c.Labels))
	if err != nil {
		return nil, fmt.Errorf("encode runner labels: %w", err)
	}
	row := q.q.QueryRowContext(ctx,
		`UPDATE workflow_jobs SET status = 'running', runner_id = $2, started_at = NOW(), heartbeat_at = NOW(),
		     lease_until = NOW() + make_interval(secs => $3)
		 WHERE id = (
		     SELECT j.id FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id
		     WHERE j.status = 'queued' AND j.runs_on <@ $1::jsonb AND j.runner_protocol <= $7
		       AND (j.gate_at IS NULL OR j.environment_id IS NOT NULL)
		       AND (r.no_secrets OR NOT EXISTS (SELECT 1 FROM pull_requests p WHERE p.id = r.pull_request_id AND p.head_branch ~* '^(refs/|[0-9a-f]{40})|(^|/)[.]'))
		       AND ($5::bigint IS NULL OR r.repo_id = $5)
		       AND ($6::bigint IS NULL OR r.repo_id IN (SELECT id FROM repositories WHERE org_id = $6))
		       AND (r.status = 'running'
		            OR (SELECT COUNT(*) FROM workflow_runs x WHERE x.repo_id = r.repo_id AND x.status = 'running') < $4)
		     ORDER BY j.queued_at, j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED)
		 RETURNING `+jobColumns, have, c.RunnerID, lease.Seconds(), maxRunning, c.RepoID, c.OrgID, c.Protocol)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim workflow job: %w", err)
	}
	return j, nil
}

func (q workflowQ) StaleQueuedJobs(ctx context.Context, cutoff time.Time) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx, `WHERE status = 'queued' AND queued_at < $1 ORDER BY id`, cutoff)
}

func (q workflowQ) LostRunningJobs(ctx context.Context, now time.Time) ([]model.WorkflowJob, error) {
	return q.queryJobs(ctx, `WHERE status = 'running' AND lease_until < $1 ORDER BY id`, now)
}

func (q workflowQ) RenewLease(ctx context.Context, jobID, runnerID int64, lease time.Duration) (bool, error) {
	res, err := q.q.ExecContext(ctx,
		`UPDATE workflow_jobs SET heartbeat_at = NOW(), lease_until = NOW() + make_interval(secs => $3)
		 WHERE id = $1 AND runner_id = $2 AND status = 'running'`, jobID, runnerID, lease.Seconds())
	if err != nil {
		return false, fmt.Errorf("renew workflow job lease: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (q workflowQ) SetJobTokenHashes(ctx context.Context, jobID int64, hash, workflowHash string) error {
	if _, err := q.q.ExecContext(ctx, `UPDATE workflow_jobs SET token_hash = $2, workflow_token_hash = $3 WHERE id = $1`, jobID, hash, workflowHash); err != nil {
		return fmt.Errorf("set workflow job tokens: %w", err)
	}
	return nil
}

func (q workflowQ) RunningJobByTokenHash(ctx context.Context, hash string) (*model.WorkflowJob, error) {
	jobs, err := q.queryJobs(ctx, `WHERE token_hash = $1 AND token_hash <> '' AND status = 'running'`, hash)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

func (q workflowQ) RunningJobByWorkflowTokenHash(ctx context.Context, hash string) (*model.WorkflowJob, error) {
	jobs, err := q.queryJobs(ctx, `WHERE workflow_token_hash = $1 AND workflow_token_hash <> '' AND status = 'running'`, hash)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

func (q workflowQ) SetStepStatus(ctx context.Context, jobID int64, position int, status model.CIStatus) (bool, error) {
	res, err := q.q.ExecContext(ctx,
		`UPDATE workflow_steps SET status = $3,
		     started_at = CASE WHEN $3 = 'running' THEN NOW() ELSE started_at END,
		     finished_at = CASE WHEN $3 IN ('success', 'failure', 'cancelled', 'skipped') THEN NOW() ELSE finished_at END
		 WHERE job_id = $1 AND position = $2`, jobID, position, status)
	if err != nil {
		return false, fmt.Errorf("set workflow step status: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}
