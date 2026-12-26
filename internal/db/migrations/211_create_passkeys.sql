-- The WebAuthn user handle: random, because a user id would clash with another instance's on the same hostname.
ALTER TABLE users ADD COLUMN IF NOT EXISTS passkey_handle BYTEA NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_passkey_handle ON users(passkey_handle) WHERE passkey_handle IS NOT NULL;

CREATE TABLE IF NOT EXISTS passkeys (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id   BYTEA NOT NULL UNIQUE,
    public_key      BYTEA NOT NULL,
    sign_count      BIGINT NOT NULL DEFAULT 0,
    aaguid          BYTEA NOT NULL,
    transports      TEXT NOT NULL DEFAULT '',
    backup_eligible BOOLEAN NOT NULL,
    backup_state    BOOLEAN NOT NULL,
    -- A passkey works only at the hostname it was made for, so a changed server.base_url leaves the row unused.
    rp_id           TEXT NOT NULL,
    name            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at    TIMESTAMPTZ NULL
);
CREATE INDEX IF NOT EXISTS idx_passkeys_user ON passkeys(user_id);

CREATE TABLE IF NOT EXISTS passkey_challenges (
    challenge_hash TEXT PRIMARY KEY,
    purpose        TEXT NOT NULL CHECK (purpose IN ('register', 'sign_in', 'second_factor', 'confirm', 'password_reset')),
    user_id        BIGINT NULL REFERENCES users(id) ON DELETE CASCADE,
    browser_hash   TEXT NOT NULL DEFAULT '',
    session        JSONB NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    CHECK ((purpose = 'sign_in') = (user_id IS NULL)),
    CHECK ((purpose = 'sign_in') = (browser_hash <> ''))
);
CREATE INDEX IF NOT EXISTS idx_passkey_challenges_expires ON passkey_challenges(expires_at);
CREATE INDEX IF NOT EXISTS idx_passkey_challenges_user ON passkey_challenges(user_id);
