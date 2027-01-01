-- Who let the people who write to the base repository push to this pull request's branch in a fork. NULL is off.
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS maintainer_edits_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_pull_requests_maintainer_edits_by ON pull_requests (maintainer_edits_by) WHERE maintainer_edits_by IS NOT NULL;
