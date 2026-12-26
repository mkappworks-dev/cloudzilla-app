-- In all three tables a NULL repo_id is the instance.
CREATE TABLE IF NOT EXISTS secret_scan_rules (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id      BIGINT REFERENCES repositories(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    expression   TEXT NOT NULL,
    tried_digest TEXT NOT NULL DEFAULT '',
    created_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at   TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_scan_rules_name ON secret_scan_rules(COALESCE(repo_id, 0), LOWER(name)) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS secret_scan_rule_modes (
    id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id  BIGINT REFERENCES repositories(id) ON DELETE CASCADE,
    rule_key TEXT NOT NULL,
    mode     TEXT NOT NULL CHECK (mode IN ('off','alert','block')),
    enforced BOOLEAN NOT NULL DEFAULT FALSE,
    CHECK (NOT enforced OR (repo_id IS NULL AND mode <> 'off'))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_scan_rule_modes_key ON secret_scan_rule_modes(COALESCE(repo_id, 0), rule_key);

CREATE TABLE IF NOT EXISTS secret_scan_paths (
    id      BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id BIGINT REFERENCES repositories(id) ON DELETE CASCADE,
    glob    TEXT NOT NULL,
    mode    TEXT NOT NULL CHECK (mode IN ('off','alert'))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_scan_paths_glob ON secret_scan_paths(COALESCE(repo_id, 0), glob);

INSERT INTO secret_scan_paths (glob, mode) VALUES
    ('**/*_test.go', 'alert'), ('**/*.test.*', 'alert'), ('**/*.spec.*', 'alert'), ('**/test/**', 'alert'),
    ('**/tests/**', 'alert'), ('**/__tests__/**', 'alert'), ('**/testdata/**', 'alert'), ('**/fixtures/**', 'alert')
ON CONFLICT DO NOTHING;

-- Expressions tried before their rule is saved.
CREATE TABLE IF NOT EXISTS secret_scan_rule_tries (
    id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id  BIGINT REFERENCES repositories(id) ON DELETE CASCADE,
    digest   TEXT NOT NULL,
    tried_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_scan_rule_tries_digest ON secret_scan_rule_tries(COALESCE(repo_id, 0), digest);

-- A re-check is due while recheck_done is behind recheck_requested, so a change made during one is not lost.
ALTER TABLE repo_secret_scans
    ADD COLUMN IF NOT EXISTS instance_paths    BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS recheck_requested BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS recheck_done      BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS recheck_closed    INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rechecked_at      TIMESTAMPTZ;
ALTER TABLE repo_secret_scans ALTER COLUMN recheck_requested SET DEFAULT 0;
UPDATE repo_secret_scans SET state = 'pending' WHERE state = 'done';

ALTER TABLE secret_scan_alerts DROP CONSTRAINT secret_scan_alerts_resolution_check;
ALTER TABLE secret_scan_alerts ADD CONSTRAINT secret_scan_alerts_resolution_check
    CHECK (resolution IN ('revoked','false_positive','used_in_tests','rule_changed'));
ALTER TABLE secret_scan_events DROP CONSTRAINT secret_scan_events_kind_check;
ALTER TABLE secret_scan_events ADD CONSTRAINT secret_scan_events_kind_check
    CHECK (kind IN ('found','blocked','closed','reopened','allowed','auto_revoked','rule_closed','rule_reopened'));
