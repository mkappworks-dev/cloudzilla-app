CREATE INDEX IF NOT EXISTS idx_workflow_jobs_deployments ON workflow_jobs (LOWER(environment), gate_at DESC, id DESC) WHERE gate_at IS NOT NULL;
