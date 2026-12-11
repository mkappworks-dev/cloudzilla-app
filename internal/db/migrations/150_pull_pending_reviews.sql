-- IF NOT EXISTS throughout: earlier migrations' tests re-run every later file over a database that already has this one.
CREATE TABLE IF NOT EXISTS pull_pending_reviews (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    pull_id    BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (pull_id, user_id)
);

ALTER TABLE pull_line_comments
    ADD COLUMN IF NOT EXISTS pending_review_id BIGINT REFERENCES pull_pending_reviews(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS review_id BIGINT REFERENCES pull_reviews(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_pull_line_comments_pending ON pull_line_comments(pending_review_id) WHERE pending_review_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_pull_line_comments_review ON pull_line_comments(review_id) WHERE review_id IS NOT NULL;
