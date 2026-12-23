-- Authors of existing pull requests start from now, not from the pull request's creation, or every old comment would be new
-- to them. Only when the table is made, so that a second run records no visit that didn't happen.
DO $$
BEGIN
    IF to_regclass('pull_visits') IS NULL THEN
        CREATE TABLE pull_visits (
            user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
            pull_id  BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
            first_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            PRIMARY KEY (user_id, pull_id)
        );
        INSERT INTO pull_visits (user_id, pull_id) SELECT author_id, id FROM pull_requests;
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS idx_pull_visits_pull ON pull_visits(pull_id);

-- A conversation is a comment without a parent, or a review thread.
CREATE TABLE IF NOT EXISTS pull_conversation_reads (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    pull_id    BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    comment_id BIGINT REFERENCES comments(id) ON DELETE CASCADE,
    thread_id  BIGINT REFERENCES pull_review_threads(id) ON DELETE CASCADE,
    seen_at    TIMESTAMPTZ NOT NULL,
    CHECK (num_nonnulls(comment_id, thread_id) = 1),
    UNIQUE (user_id, comment_id),
    UNIQUE (user_id, thread_id)
);
CREATE INDEX IF NOT EXISTS idx_pull_conversation_reads_pull ON pull_conversation_reads(pull_id);
CREATE INDEX IF NOT EXISTS idx_pull_conversation_reads_comment ON pull_conversation_reads(comment_id);
CREATE INDEX IF NOT EXISTS idx_pull_conversation_reads_thread ON pull_conversation_reads(thread_id);
