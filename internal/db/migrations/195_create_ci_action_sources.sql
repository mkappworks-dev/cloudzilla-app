CREATE TABLE IF NOT EXISTS ci_action_sources (
    id BIGSERIAL PRIMARY KEY,
    host TEXT NOT NULL,
    path TEXT NOT NULL,
    sha TEXT NOT NULL,
    size BIGINT NOT NULL,
    storage_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (host, path, sha)
);
CREATE INDEX IF NOT EXISTS idx_ci_action_sources_last_used ON ci_action_sources (last_used_at);
