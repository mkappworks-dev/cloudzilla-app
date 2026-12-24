-- The typed values a workflow_dispatch Run started with; NULL for any other Run. A re-run reads them again.
ALTER TABLE workflow_runs ADD COLUMN IF NOT EXISTS inputs JSONB;
