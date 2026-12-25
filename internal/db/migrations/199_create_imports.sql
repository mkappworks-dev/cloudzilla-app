-- stage says where a claimed job starts: 'publish' means a crash left a repository row whose content may not be in
-- place. lease_holder changes at every claim, so a worker that lost its lease can't record a result.
CREATE TABLE IF NOT EXISTS imports (
    id                    TEXT PRIMARY KEY,
    user_id               BIGINT REFERENCES users(id) ON DELETE SET NULL,
    repo_id               BIGINT REFERENCES repositories(id) ON DELETE CASCADE,
    source_url            TEXT NOT NULL,
    auth_username         TEXT NOT NULL DEFAULT '',
    has_token             BOOLEAN NOT NULL DEFAULT FALSE,
    token_enc             BYTEA,
    owner_id              BIGINT NOT NULL DEFAULT 0,
    org_id                BIGINT NOT NULL DEFAULT 0,
    owner_name            TEXT NOT NULL,
    name                  TEXT NOT NULL,
    description           TEXT NOT NULL DEFAULT '',
    private               BOOLEAN NOT NULL DEFAULT TRUE,
    mirror                BOOLEAN NOT NULL DEFAULT FALSE,
    mirror_interval_secs  BIGINT NOT NULL DEFAULT 0,
    provider              TEXT NOT NULL DEFAULT '',
    with_issues           BOOLEAN NOT NULL DEFAULT FALSE,
    with_pulls            BOOLEAN NOT NULL DEFAULT FALSE,
    with_wiki             BOOLEAN NOT NULL DEFAULT FALSE,
    with_releases         BOOLEAN NOT NULL DEFAULT FALSE,
    source_private        BOOLEAN NOT NULL DEFAULT FALSE,
    public_confirmed      BOOLEAN NOT NULL DEFAULT FALSE,
    number_floor          INTEGER NOT NULL DEFAULT 0,
    token_account         TEXT NOT NULL DEFAULT '',
    status                TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'waiting', 'paused', 'done', 'failed', 'cancelled')),
    stage                 TEXT NOT NULL DEFAULT 'clone',
    cursor                TEXT NOT NULL DEFAULT '',
    records               INTEGER NOT NULL DEFAULT 0,
    progress              TEXT NOT NULL DEFAULT '',
    error                 TEXT NOT NULL DEFAULT '',
    warning               TEXT NOT NULL DEFAULT '',
    resume_at             TIMESTAMPTZ,
    deadline              TIMESTAMPTZ,
    cancel_requested      BOOLEAN NOT NULL DEFAULT FALSE,
    lease_holder          TEXT NOT NULL DEFAULT '',
    lease_until           TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at           TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_imports_user ON imports (user_id);
CREATE INDEX IF NOT EXISTS idx_imports_repo ON imports (repo_id);
CREATE INDEX IF NOT EXISTS idx_imports_unfinished ON imports (lease_until) WHERE status IN ('queued', 'running', 'waiting');
