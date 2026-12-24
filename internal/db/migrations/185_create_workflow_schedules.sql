ALTER TABLE workflow_runs DROP CONSTRAINT IF EXISTS workflow_runs_event_check;
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_runs_event_check
    CHECK (event IN ('push', 'pull_request', 'workflow_dispatch', 'schedule'));

-- A cache of the default branch's workflow files, rebuilt when that branch moves.
CREATE TABLE IF NOT EXISTS workflow_schedules (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    workflow_path TEXT NOT NULL,
    cron TEXT NOT NULL,
    next_run_at TIMESTAMPTZ NOT NULL,
    claimed_until TIMESTAMPTZ,
    UNIQUE (repo_id, workflow_path, cron)
);
CREATE INDEX IF NOT EXISTS idx_workflow_schedules_next_run ON workflow_schedules(next_run_at);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_scheduled ON workflow_runs(repo_id, workflow_path, created_at) WHERE event = 'schedule';
