-- IF NOT EXISTS: earlier migrations' tests re-run every later file over a database that already has this one.
CREATE TABLE IF NOT EXISTS pull_file_views (
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    pull_id   BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    path      TEXT NOT NULL,
    blob_sha  TEXT NOT NULL,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, pull_id, path)
);
CREATE INDEX IF NOT EXISTS idx_pull_file_views_pull ON pull_file_views(pull_id);
