ALTER TABLE notifications
    DROP CONSTRAINT IF EXISTS notifications_type_check;

ALTER TABLE notifications
    ADD CONSTRAINT notifications_type_check CHECK (type IN (
        'issue_comment','pr_comment',
        'issue_closed','issue_reopened',
        'pr_merged','pr_closed','pr_opened',
        'pr_review','mention','discussion_reply',
        'repo_transfer',
        'secret_alert','secret_allowed','token_revoked',
        'review_requested','assigned','run_failed','mirror_failed'
    ));

ALTER TABLE thread_subscriptions
    DROP CONSTRAINT IF EXISTS thread_subscriptions_reason_check;

ALTER TABLE thread_subscriptions
    ADD CONSTRAINT thread_subscriptions_reason_check
        CHECK (reason IN ('author','comment','review','review_request','mention','assign','manual'));

-- Off by default: a watcher asked to follow a repo's conversations, not every red build.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS notify_run_failures BOOLEAN NOT NULL DEFAULT FALSE;
