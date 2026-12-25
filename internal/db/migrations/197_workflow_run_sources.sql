ALTER TABLE workflow_runs ADD COLUMN IF NOT EXISTS fetching_since TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS workflow_runs_fetching_idx ON workflow_runs (fetching_since) WHERE fetching_since IS NOT NULL;

-- file is empty until an outside source is fetched. repo_id has no foreign key: a deleted repository must read as gone.
CREATE TABLE IF NOT EXISTS workflow_run_sources (
    id         BIGSERIAL PRIMARY KEY,
    run_id     BIGINT  NOT NULL REFERENCES workflow_runs (id) ON DELETE CASCADE,
    parent     TEXT    NOT NULL,
    written    TEXT    NOT NULL,
    host       TEXT    NOT NULL DEFAULT '',
    owner      TEXT    NOT NULL DEFAULT '',
    repo       TEXT    NOT NULL DEFAULT '',
    ref        TEXT    NOT NULL DEFAULT '',
    sha        TEXT    NOT NULL DEFAULT '',
    file       TEXT    NOT NULL DEFAULT '',
    content    BYTEA   NOT NULL DEFAULT '',
    same_owner BOOLEAN NOT NULL DEFAULT FALSE,
    repo_id    BIGINT  NOT NULL DEFAULT 0,
    UNIQUE (run_id, parent, written)
);
CREATE INDEX IF NOT EXISTS workflow_run_sources_outside_idx ON workflow_run_sources (host, sha) WHERE host <> '';
