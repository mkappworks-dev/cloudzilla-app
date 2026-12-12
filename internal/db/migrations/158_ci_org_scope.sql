ALTER TABLE ci_secrets ADD COLUMN IF NOT EXISTS org_id BIGINT REFERENCES organizations(id) ON DELETE CASCADE;
ALTER TABLE ci_secrets ALTER COLUMN repo_id DROP NOT NULL;
ALTER TABLE ci_secrets DROP CONSTRAINT IF EXISTS ci_secrets_owner_check;
ALTER TABLE ci_secrets ADD CONSTRAINT ci_secrets_owner_check CHECK ((repo_id IS NULL) <> (org_id IS NULL));
CREATE UNIQUE INDEX IF NOT EXISTS idx_ci_secrets_org_name ON ci_secrets(org_id, name) WHERE org_id IS NOT NULL;

ALTER TABLE ci_runners ADD COLUMN IF NOT EXISTS org_id BIGINT REFERENCES organizations(id) ON DELETE CASCADE;
ALTER TABLE ci_runners DROP CONSTRAINT IF EXISTS ci_runners_scope_check;
ALTER TABLE ci_runners DROP CONSTRAINT IF EXISTS ci_runners_check;
ALTER TABLE ci_runners DROP CONSTRAINT IF EXISTS ci_runners_scope_owner_check;
ALTER TABLE ci_runners ADD CONSTRAINT ci_runners_scope_check CHECK (scope IN ('instance', 'repository', 'organization'));
ALTER TABLE ci_runners ADD CONSTRAINT ci_runners_scope_owner_check CHECK (
    (scope = 'repository') = (repo_id IS NOT NULL) AND (scope = 'organization') = (org_id IS NOT NULL));
CREATE INDEX IF NOT EXISTS idx_ci_runners_org ON ci_runners(org_id) WHERE org_id IS NOT NULL;

ALTER TABLE ci_runner_registration_tokens ADD COLUMN IF NOT EXISTS org_id BIGINT REFERENCES organizations(id) ON DELETE CASCADE;
ALTER TABLE ci_runner_registration_tokens DROP CONSTRAINT IF EXISTS ci_runner_registration_tokens_scope_check;
ALTER TABLE ci_runner_registration_tokens DROP CONSTRAINT IF EXISTS ci_runner_registration_tokens_check;
ALTER TABLE ci_runner_registration_tokens DROP CONSTRAINT IF EXISTS ci_runner_registration_tokens_scope_owner_check;
ALTER TABLE ci_runner_registration_tokens ADD CONSTRAINT ci_runner_registration_tokens_scope_check CHECK (scope IN ('instance', 'repository', 'organization'));
ALTER TABLE ci_runner_registration_tokens ADD CONSTRAINT ci_runner_registration_tokens_scope_owner_check CHECK (
    (scope = 'repository') = (repo_id IS NOT NULL) AND (scope = 'organization') = (org_id IS NOT NULL));
