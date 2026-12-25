-- environment_expr and environment_url_expr are as written in the workflow file. environment is the resolved name, kept
-- after the environment itself is deleted.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS environment_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS environment_url_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS environment TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS environment_url TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS environment_id BIGINT REFERENCES ci_environments(id) ON DELETE SET NULL;
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS gate_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_workflow_jobs_environment ON workflow_jobs(environment_id, id DESC) WHERE environment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_workflow_jobs_at_gate ON workflow_jobs(run_id) WHERE gate_at IS NOT NULL AND status IN ('waiting', 'queued');

-- Everyone who triggered or re-ran the Run, for "the person who started a run can't approve it".
ALTER TABLE workflow_runs ADD COLUMN IF NOT EXISTS starters JSONB NOT NULL DEFAULT '[]';
