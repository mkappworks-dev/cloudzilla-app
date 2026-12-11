-- The digest slot (08:00 UTC) a user's digest was last claimed for, so only one instance sends it.
ALTER TABLE users ADD COLUMN IF NOT EXISTS last_digest_at TIMESTAMPTZ;
