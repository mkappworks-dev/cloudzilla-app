-- 'scim' holds the SCIM switch and settings, 'groups' where group membership comes from. Rows of their own, so saving the
-- SAML form can't drop them.
ALTER TABLE sso_configs DROP CONSTRAINT IF EXISTS sso_configs_provider_check;
ALTER TABLE sso_configs ADD CONSTRAINT sso_configs_provider_check CHECK (provider IN ('ldap', 'saml', 'scim', 'groups'));

-- Set only by SCIM's own suspension, which is the only kind SCIM may lift.
ALTER TABLE users ADD COLUMN IF NOT EXISTS suspended_by_scim BOOLEAN NOT NULL DEFAULT FALSE;

-- Belongs to the instance: suspending or deleting its creator must not stop provisioning.
CREATE TABLE IF NOT EXISTS scim_tokens (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          TEXT        NOT NULL,
    token_hash    TEXT        NOT NULL UNIQUE,
    created_by_id BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ,
    last_used_at  TIMESTAMPTZ
);

-- The accounts the identity provider manages. The idp_ columns are what it last sent, so a value counts as changed
-- against them and not against the account, whose owner may have edited it since.
CREATE TABLE IF NOT EXISTS scim_users (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        BIGINT      NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    idp_username   TEXT        NOT NULL,
    external_id    TEXT        NOT NULL DEFAULT '',
    idp_email      TEXT        NOT NULL,
    idp_name       JSONB       NOT NULL DEFAULT '{}',
    active         BOOLEAN     NOT NULL DEFAULT TRUE,
    -- The username SCIM chose, or empty. A record of the past: a rename leaves it alone, which is how SCIM knows the name
    -- is no longer its own to change.
    given_username TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS scim_users_idp_username_key ON scim_users (lower(idp_username));
CREATE UNIQUE INDEX IF NOT EXISTS scim_users_external_id_key ON scim_users (external_id) WHERE external_id <> '';

-- What SCIM asked for and was refused, one row per identity and kind however often it is retried.
CREATE TABLE IF NOT EXISTS scim_conflicts (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind            TEXT        NOT NULL CHECK (kind IN ('create', 'identity', 'rename', 'email')),
    -- 'user:<id>' for a provisioned account; otherwise the externalId, or the userName when there is none.
    identity_key    TEXT        NOT NULL,
    reason          TEXT        NOT NULL,
    -- The account in the way, or the one the change was meant for.
    user_id         BIGINT      REFERENCES users(id) ON DELETE CASCADE,
    idp_username    TEXT        NOT NULL,
    external_id     TEXT        NOT NULL DEFAULT '',
    idp_email       TEXT        NOT NULL DEFAULT '',
    idp_name        JSONB       NOT NULL DEFAULT '{}',
    active          BOOLEAN     NOT NULL DEFAULT TRUE,
    wanted_username TEXT        NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (kind, identity_key)
);
CREATE INDEX IF NOT EXISTS idx_scim_conflicts_user ON scim_conflicts (user_id);
