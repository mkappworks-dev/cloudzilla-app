-- A followed notification names a person, not a repository, so it is the first row with no repo_id.
ALTER TABLE notifications
    ALTER COLUMN repo_id DROP NOT NULL;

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
        'review_requested','assigned','run_failed','mirror_failed',
        'auto_merge_disabled','followed'
    ));
