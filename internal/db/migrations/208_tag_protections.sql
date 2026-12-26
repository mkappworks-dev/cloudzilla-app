CREATE TABLE IF NOT EXISTS tag_protections (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id            BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    pattern            TEXT        NOT NULL,
    restrict_creation  BOOLEAN     NOT NULL DEFAULT false,
    allow_workflows    BOOLEAN     NOT NULL DEFAULT false,
    allow_admin_bypass BOOLEAN     NOT NULL DEFAULT false,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (repo_id, pattern)
);

-- 'create' counts only while restrict_creation is set; 'move' always does, and with no row nobody may move or delete.
CREATE TABLE IF NOT EXISTS tag_protection_allowances (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    protection_id BIGINT NOT NULL REFERENCES tag_protections(id) ON DELETE CASCADE,
    kind          TEXT   NOT NULL CHECK (kind IN ('create', 'move')),
    user_id       BIGINT REFERENCES users(id) ON DELETE CASCADE,
    team_id       BIGINT REFERENCES teams(id) ON DELETE CASCADE,
    CHECK ((user_id IS NULL) <> (team_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_tag_allowances_user ON tag_protection_allowances (protection_id, kind, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_tag_allowances_team ON tag_protection_allowances (protection_id, kind, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_tag_allowances_user_id ON tag_protection_allowances (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_tag_allowances_team_id ON tag_protection_allowances (team_id) WHERE team_id IS NOT NULL;
