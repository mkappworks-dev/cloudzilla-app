-- call is set on a Job that calls a Workflow and is never claimed. parent is the name of that Job, for the Jobs of the
-- called Workflow. secret_names is NULL when the Job may read every secret.
ALTER TABLE workflow_jobs
    ADD COLUMN call JSONB,
    ADD COLUMN call_inputs JSONB,
    ADD COLUMN parent TEXT NOT NULL DEFAULT '',
    ADD COLUMN secret_names JSONB,
    ADD COLUMN cache_namespace TEXT NOT NULL DEFAULT '',
    ADD COLUMN workflows JSONB NOT NULL DEFAULT '[]';
