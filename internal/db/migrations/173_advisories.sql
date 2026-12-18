-- OSV advisories loaded by `cz-admin advisories sync`; a sync replaces one package manager's rows at a time.
CREATE TABLE IF NOT EXISTS advisories (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    osv_id       TEXT NOT NULL UNIQUE,
    summary      TEXT NOT NULL DEFAULT '',
    severity     TEXT NOT NULL CHECK (severity IN ('low', 'moderate', 'high', 'critical', 'unknown')),
    published_at TIMESTAMPTZ,
    modified_at  TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS advisory_affected (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    advisory_id BIGINT NOT NULL REFERENCES advisories(id) ON DELETE CASCADE,
    package_mgr TEXT NOT NULL,
    package     TEXT NOT NULL,
    ranges      JSONB NOT NULL DEFAULT '[]',
    versions    TEXT[] NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_advisory_affected_package ON advisory_affected (package_mgr, package);
CREATE INDEX IF NOT EXISTS idx_advisory_affected_advisory ON advisory_affected (advisory_id);

CREATE TABLE IF NOT EXISTS advisory_feeds (
    package_mgr    TEXT PRIMARY KEY,
    synced_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    advisory_count INT NOT NULL DEFAULT 0,
    source         TEXT NOT NULL DEFAULT ''
);
