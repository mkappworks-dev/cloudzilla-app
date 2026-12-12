-- A push mirror copies the repo's branches and tags to remote_url. Scheduling
-- columns work as in repo_mirrors; sync_on_push makes a push to the repo set
-- next_sync_at, and requested_at after claimed_at outlives the running sync's result.
CREATE TABLE IF NOT EXISTS push_mirrors (
    id                   BIGSERIAL   PRIMARY KEY,
    repo_id              BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    remote_url           TEXT        NOT NULL,
    auth_username        TEXT        NOT NULL DEFAULT '',
    auth_token_enc       BYTEA,
    keep_divergent_refs  BOOLEAN     NOT NULL DEFAULT FALSE,
    sync_on_push         BOOLEAN     NOT NULL DEFAULT TRUE,
    interval_seconds     INTEGER     NOT NULL CHECK (interval_seconds > 0),
    next_sync_at         TIMESTAMPTZ NOT NULL,
    lease_until          TIMESTAMPTZ,
    claimed_at           TIMESTAMPTZ,
    requested_at         TIMESTAMPTZ,
    last_sync_at         TIMESTAMPTZ,
    last_success_at      TIMESTAMPTZ,
    last_error           TEXT        NOT NULL DEFAULT '',
    consecutive_failures INTEGER     NOT NULL DEFAULT 0,
    created_by           BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_push_mirrors_repo_id ON push_mirrors(repo_id);
CREATE INDEX IF NOT EXISTS idx_push_mirrors_next_sync_at ON push_mirrors(next_sync_at);
