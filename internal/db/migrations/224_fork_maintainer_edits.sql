-- Who let the people who write to the base repository push to this pull request's branch in a fork. NULL is off.
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS maintainer_edits_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_pull_requests_maintainer_edits_by ON pull_requests (maintainer_edits_by) WHERE maintainer_edits_by IS NOT NULL;

-- Every commit that such a push made the tip of a fork's branch. No Run of a pull request inside the fork starts from one.
CREATE TABLE IF NOT EXISTS maintainer_commits (
    repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    sha     TEXT   NOT NULL,
    PRIMARY KEY (repo_id, sha)
);
