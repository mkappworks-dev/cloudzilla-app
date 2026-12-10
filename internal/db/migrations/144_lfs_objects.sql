-- One object per oid, shared by every repository. unlinked_at is when the last link went; the sweep deletes the
-- object after the grace period, so a row is never removed while a link references it.
CREATE TABLE IF NOT EXISTS lfs_blobs (
    oid         TEXT PRIMARY KEY,
    size        BIGINT NOT NULL CHECK (size >= 0),
    unlinked_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS lfs_blobs_unlinked ON lfs_blobs (unlinked_at) WHERE unlinked_at IS NOT NULL;

-- A link is what lets a repository read an object; knowing an oid grants nothing (ADR 0006).
CREATE TABLE IF NOT EXISTS lfs_objects (
    repo_id    BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    oid        TEXT   NOT NULL REFERENCES lfs_blobs(oid),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (repo_id, oid)
);
CREATE INDEX IF NOT EXISTS lfs_objects_oid ON lfs_objects (oid);
