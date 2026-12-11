-- Earlier migrations' tests re-run every later file over a database that already has this one applied.
DO $$
BEGIN
IF to_regclass('pull_review_threads') IS NOT NULL THEN
    RETURN;
END IF;

CREATE TABLE pull_review_threads (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    pull_id          BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    repo_id          BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    path             TEXT NOT NULL,
    diff_side        TEXT NOT NULL DEFAULT 'right' CHECK (diff_side IN ('left', 'right')),
    line             INTEGER NOT NULL,
    anchor_blob      TEXT NOT NULL DEFAULT '',
    started_by_id    BIGINT NOT NULL REFERENCES users(id),
    started_by_name  TEXT NOT NULL DEFAULT '',
    outdated_at      TIMESTAMPTZ,
    resolved_by_id   BIGINT REFERENCES users(id),
    resolved_by_name TEXT NOT NULL DEFAULT '',
    resolved_at      TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_pull_review_threads_pull ON pull_review_threads(pull_id);

ALTER TABLE pull_line_comments
    ADD COLUMN thread_id BIGINT REFERENCES pull_review_threads(id) ON DELETE CASCADE;

INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, started_by_id, started_by_name, created_at)
SELECT pull_id, repo_id, path, diff_side, line, author_id, author_name, created_at
FROM (
    SELECT DISTINCT ON (pull_id, diff_side, path, line)
           id, pull_id, repo_id, path, diff_side, line, author_id, author_name, created_at
    FROM pull_line_comments
    ORDER BY pull_id, diff_side, path, line, created_at, id
) first_comments
ORDER BY created_at, id;

UPDATE pull_line_comments c SET thread_id = t.id
FROM pull_review_threads t
WHERE t.pull_id = c.pull_id AND t.diff_side = c.diff_side AND t.path = c.path AND t.line = c.line;

ALTER TABLE pull_line_comments
    ALTER COLUMN thread_id SET NOT NULL,
    DROP COLUMN path,
    DROP COLUMN diff_side,
    DROP COLUMN line;
CREATE INDEX idx_pull_line_comments_thread ON pull_line_comments(thread_id);

END
$$;
