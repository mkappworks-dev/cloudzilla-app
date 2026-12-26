-- Rows group sync added, and the only ones it may remove. Existing members were added by hand.
ALTER TABLE org_members  ADD COLUMN IF NOT EXISTS synced BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE team_members ADD COLUMN IF NOT EXISTS synced BOOLEAN NOT NULL DEFAULT FALSE;

-- A group at the identity provider. For 'scim' the name is its displayName, which may change; for 'saml' it is the
-- attribute value, kept only while a mapping uses it.
CREATE TABLE IF NOT EXISTS idp_groups (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    uuid        UUID        NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    source      TEXT        NOT NULL CHECK (source IN ('scim', 'saml')),
    name        TEXT        NOT NULL,
    external_id TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idp_groups_scim_name_key ON idp_groups (lower(name)) WHERE source = 'scim';
CREATE UNIQUE INDEX IF NOT EXISTS idp_groups_saml_name_key ON idp_groups (name) WHERE source = 'saml';
CREATE UNIQUE INDEX IF NOT EXISTS idp_groups_external_id_key ON idp_groups (external_id) WHERE external_id <> '';

CREATE TABLE IF NOT EXISTS idp_group_members (
    group_id BIGINT NOT NULL REFERENCES idp_groups(id) ON DELETE CASCADE,
    user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_idp_group_members_user ON idp_group_members (user_id);

-- Without a team it gives membership of the organization alone; a team includes it.
CREATE TABLE IF NOT EXISTS group_mappings (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    group_id   BIGINT      NOT NULL REFERENCES idp_groups(id) ON DELETE CASCADE,
    org_id     BIGINT      NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    team_id    BIGINT      REFERENCES teams(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE NULLS NOT DISTINCT (group_id, org_id, team_id)
);
CREATE INDEX IF NOT EXISTS idx_group_mappings_org ON group_mappings (org_id);
CREATE INDEX IF NOT EXISTS idx_group_mappings_team ON group_mappings (team_id);
