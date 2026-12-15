-- The commit a repository's dependency rows were read from; written with them in one transaction.
CREATE TABLE IF NOT EXISTS repo_dependency_scans (
    repo_id    BIGINT PRIMARY KEY REFERENCES repositories(id) ON DELETE CASCADE,
    commit_sha TEXT NOT NULL,
    branch     TEXT NOT NULL,
    scanned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
