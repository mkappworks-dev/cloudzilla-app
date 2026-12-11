-- IF NOT EXISTS throughout: earlier migrations' tests re-run every later file over a database that already has this one.
-- Keyed by the identifier a sign-in submitted, not by user: a name with no account is throttled the same way, so a
-- lockout never shows which accounts exist. A database table, so every instance shares one budget.
CREATE TABLE IF NOT EXISTS login_failures (
    identifier     TEXT PRIMARY KEY,
    failures       INTEGER     NOT NULL,
    last_failed_at TIMESTAMPTZ NOT NULL,
    locked_until   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_login_failures_last_failed ON login_failures(last_failed_at);
