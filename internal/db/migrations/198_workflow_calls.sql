-- call is set on a Job that calls a Workflow and is never claimed. parent is the name of that Job, for the Jobs of the
-- called Workflow. secret_names is NULL when the Job may read every secret.
ALTER TABLE workflow_jobs
    ADD COLUMN IF NOT EXISTS call JSONB,
    ADD COLUMN IF NOT EXISTS call_inputs JSONB,
    ADD COLUMN IF NOT EXISTS parent TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS secret_names JSONB,
    ADD COLUMN IF NOT EXISTS cache_namespace TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS workflows JSONB NOT NULL DEFAULT '[]';
