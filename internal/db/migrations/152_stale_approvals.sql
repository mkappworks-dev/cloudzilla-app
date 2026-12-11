-- IF NOT EXISTS throughout: earlier migrations' tests re-run every later file over a database that already has this one.
-- An empty commit_sha is a review from before it was recorded: a rule that ignores stale approvals never counts it.
ALTER TABLE pull_reviews ADD COLUMN IF NOT EXISTS commit_sha TEXT NOT NULL DEFAULT '';
-- Off for existing rules so an upgrade blocks no merge; the create form and API default new rules to on.
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS ignore_stale_approvals BOOLEAN NOT NULL DEFAULT false;
