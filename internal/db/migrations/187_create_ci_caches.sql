CREATE TABLE IF NOT EXISTS ci_caches (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id BIGINT NOT NULL,
    scope TEXT NOT NULL,
    key TEXT NOT NULL,
    version TEXT NOT NULL,
    size BIGINT NOT NULL,
    sha256 TEXT NOT NULL,
    storage_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (repo_id, scope, version, key)
);
CREATE INDEX IF NOT EXISTS idx_ci_caches_repo_used ON ci_caches(repo_id, last_used_at);
CREATE INDEX IF NOT EXISTS idx_ci_caches_used ON ci_caches(last_used_at);
