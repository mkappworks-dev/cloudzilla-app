-- A thread the user starred. Keyed by thread, not notification, so later notifications on it stay saved, and the
-- read-notification sweep skips it. No FK on number, as in thread_subscriptions.
CREATE TABLE IF NOT EXISTS saved_threads (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    repo_id    BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('issue','pull','discussion')),
    number     BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, repo_id, kind, number)
);
