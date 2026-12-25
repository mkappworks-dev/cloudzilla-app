CREATE TABLE IF NOT EXISTS ci_environments (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    wait_minutes INTEGER NOT NULL DEFAULT 0 CHECK (wait_minutes BETWEEN 0 AND 43200),
    -- Its own column, so that an environment whose reviewers were all deleted stays closed.
    require_review BOOLEAN NOT NULL DEFAULT FALSE,
    block_self_approval BOOLEAN NOT NULL DEFAULT FALSE,
    allow_admin_bypass BOOLEAN NOT NULL DEFAULT FALSE,
    restrict_refs BOOLEAN NOT NULL DEFAULT TRUE,
    branch_patterns JSONB NOT NULL DEFAULT '[]',
    tag_patterns JSONB NOT NULL DEFAULT '[]',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ci_environments_repo_name ON ci_environments(repo_id, LOWER(name));

CREATE TABLE IF NOT EXISTS ci_environment_reviewers (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    environment_id BIGINT NOT NULL REFERENCES ci_environments(id) ON DELETE CASCADE,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    team_id BIGINT REFERENCES teams(id) ON DELETE CASCADE,
    CHECK ((user_id IS NULL) <> (team_id IS NULL)),
    UNIQUE (environment_id, user_id),
    UNIQUE (environment_id, team_id)
);
CREATE INDEX IF NOT EXISTS idx_ci_environment_reviewers_user ON ci_environment_reviewers(user_id);
CREATE INDEX IF NOT EXISTS idx_ci_environment_reviewers_team ON ci_environment_reviewers(team_id);

ALTER TABLE ci_secrets ADD COLUMN IF NOT EXISTS environment_id BIGINT REFERENCES ci_environments(id) ON DELETE CASCADE;
ALTER TABLE ci_secrets DROP CONSTRAINT IF EXISTS ci_secrets_owner_check;
ALTER TABLE ci_secrets ADD CONSTRAINT ci_secrets_owner_check CHECK (num_nonnulls(repo_id, org_id, environment_id) = 1);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ci_secrets_environment_name ON ci_secrets(environment_id, name) WHERE environment_id IS NOT NULL;
