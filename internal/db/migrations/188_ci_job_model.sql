-- What a cz-runner has to understand to run the Job, and what each runner said it does.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS runner_protocol INT NOT NULL DEFAULT 0;
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS services JSONB NOT NULL DEFAULT '[]';
ALTER TABLE ci_runners ADD COLUMN IF NOT EXISTS protocol INT NOT NULL DEFAULT 0;
ALTER TABLE workflow_steps ADD COLUMN IF NOT EXISTS step_id TEXT NOT NULL DEFAULT '';
-- outputs holds the templates from the Workflow file, output_values what the runner made of them.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS outputs JSONB NOT NULL DEFAULT '{}';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS output_values JSONB NOT NULL DEFAULT '{}';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS caches JSONB NOT NULL DEFAULT '[]';
-- The size of output_values, so that adding up what a Job may read does not load them.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS output_bytes INT NOT NULL DEFAULT 0;
