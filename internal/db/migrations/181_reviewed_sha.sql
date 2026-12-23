-- commit_sha stays with a standing verdict when its author comments later; reviewed_sha is the head they last reviewed.
ALTER TABLE pull_reviews ADD COLUMN IF NOT EXISTS reviewed_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE pull_reviews ADD COLUMN IF NOT EXISTS reviewed_at TIMESTAMPTZ;

UPDATE pull_reviews SET reviewed_sha = commit_sha, reviewed_at = COALESCE(submitted_at, created_at)
WHERE reviewed_at IS NULL AND state <> 'requested';
