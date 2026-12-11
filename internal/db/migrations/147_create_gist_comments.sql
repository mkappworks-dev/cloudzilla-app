CREATE TABLE IF NOT EXISTS gist_comments (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    gist_id    TEXT   NOT NULL REFERENCES gists(id) ON DELETE CASCADE,
    author_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body       TEXT   NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_gist_comments_gist ON gist_comments(gist_id, id);
