-- What a cz-runner has to understand to run the Job, and what each runner said it does.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS runner_protocol INT NOT NULL DEFAULT 0;
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS services JSONB NOT NULL DEFAULT '[]';
ALTER TABLE ci_runners ADD COLUMN IF NOT EXISTS protocol INT NOT NULL DEFAULT 0;
