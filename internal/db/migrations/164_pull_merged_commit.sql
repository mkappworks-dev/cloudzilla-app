ALTER TABLE pull_requests
    ADD COLUMN IF NOT EXISTS merged_commit_sha TEXT;
