-- IF NOT EXISTS throughout: earlier migrations' tests re-run every later file over a database that already has this one.
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS require_resolved_threads BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS require_signed_commits BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS require_code_owner_review BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS allow_admin_bypass BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS restrict_pushes BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS restrict_merges BOOLEAN NOT NULL DEFAULT false;

-- restrict_pushes / restrict_merges say a list was saved non-empty: while set, only listed users and team members act,
-- even if deleting them has emptied the list. Unset, anyone with write access may.
CREATE TABLE IF NOT EXISTS branch_protection_allowances (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    protection_id BIGINT NOT NULL REFERENCES branch_protections(id) ON DELETE CASCADE,
    kind          TEXT   NOT NULL CHECK (kind IN ('push', 'merge')),
    user_id       BIGINT REFERENCES users(id) ON DELETE CASCADE,
    team_id       BIGINT REFERENCES teams(id) ON DELETE CASCADE,
    CHECK ((user_id IS NULL) <> (team_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bp_allowances_user ON branch_protection_allowances (protection_id, kind, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_bp_allowances_team ON branch_protection_allowances (protection_id, kind, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_bp_allowances_team_id ON branch_protection_allowances (team_id) WHERE team_id IS NOT NULL;
