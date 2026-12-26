CREATE TABLE IF NOT EXISTS repo_push_rules (
    repo_id                BIGINT      PRIMARY KEY REFERENCES repositories(id) ON DELETE CASCADE,
    max_file_bytes         BIGINT      CHECK (max_file_bytes BETWEEN 1 AND 2147483648),
    protected_paths        TEXT[]      NOT NULL DEFAULT '{}',
    commit_message_pattern TEXT        NOT NULL DEFAULT '',
    allow_admin_bypass     BOOLEAN     NOT NULL DEFAULT false,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Who may change protected_paths; with no row nobody may.
CREATE TABLE IF NOT EXISTS repo_push_rule_allowances (
    id      BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id BIGINT NOT NULL REFERENCES repo_push_rules(repo_id) ON DELETE CASCADE,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    team_id BIGINT REFERENCES teams(id) ON DELETE CASCADE,
    CHECK ((user_id IS NULL) <> (team_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_push_rule_allowances_user ON repo_push_rule_allowances (repo_id, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_push_rule_allowances_team ON repo_push_rule_allowances (repo_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_push_rule_allowances_user_id ON repo_push_rule_allowances (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_push_rule_allowances_team_id ON repo_push_rule_allowances (team_id) WHERE team_id IS NOT NULL;
