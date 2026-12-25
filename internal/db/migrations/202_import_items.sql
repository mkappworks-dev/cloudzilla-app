-- What an import has brought into a repository, so that a resumed or retried job adds nothing twice and never brings
-- back what was deleted here since. local_id has no foreign key for that reason.
CREATE TABLE IF NOT EXISTS import_items (
    repo_id     BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    source_key  TEXT NOT NULL,
    local_id    BIGINT NOT NULL DEFAULT 0,
    state       TEXT NOT NULL CHECK (state IN ('done', 'problem', 'left_out')),
    reason      TEXT NOT NULL DEFAULT '',
    source_url  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (repo_id, kind, source_key)
);
CREATE INDEX IF NOT EXISTS idx_import_items_problems ON import_items (repo_id, created_at) WHERE state = 'problem';
