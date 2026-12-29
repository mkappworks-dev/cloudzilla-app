CREATE TABLE IF NOT EXISTS deleted_conversations (
    repo_id    BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL CHECK (kind IN ('issue', 'pull', 'discussion')),
    number     INTEGER     NOT NULL,
    was_hidden BOOLEAN     NOT NULL,
    deleted_by BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    cleanup    JSONB,
    PRIMARY KEY (repo_id, kind, number)
);
CREATE INDEX IF NOT EXISTS idx_deleted_conversations_cleanup ON deleted_conversations (deleted_at) WHERE cleanup IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_deleted_conversations_deleted_by ON deleted_conversations (deleted_by) WHERE deleted_by IS NOT NULL;

CREATE TABLE IF NOT EXISTS deletion_requests (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id      BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    kind         TEXT        NOT NULL CHECK (kind IN ('issue', 'pull', 'discussion')),
    number       INTEGER     NOT NULL,
    requested_by BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason       TEXT        NOT NULL DEFAULT '',
    state        TEXT        NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'declined')),
    decided_by   BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    answer       TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    decided_at   TIMESTAMPTZ,
    UNIQUE (repo_id, kind, number)
);
CREATE INDEX IF NOT EXISTS idx_deletion_requests_requested_by ON deletion_requests (requested_by);
CREATE INDEX IF NOT EXISTS idx_deletion_requests_decided_by ON deletion_requests (decided_by) WHERE decided_by IS NOT NULL;

ALTER TABLE repo_contribution_levels ADD COLUMN IF NOT EXISTS deletion_requests BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE repositories ADD COLUMN IF NOT EXISTS strict_commits_since TIMESTAMPTZ;

ALTER TABLE events ADD COLUMN IF NOT EXISTS pull_id BIGINT REFERENCES pull_requests(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_events_pull ON events(pull_id) WHERE pull_id IS NOT NULL;

UPDATE events e SET pull_id = p.id
FROM pull_requests p
WHERE e.pull_id IS NULL AND p.repo_id = e.repo_id AND p.number::text = e.payload->>'number'
  AND e.event_type IN ('pr_opened', 'pr_merged', 'pr_closed');
UPDATE events e SET pull_id = c.pull_id
FROM comments c
WHERE e.pull_id IS NULL AND c.id = e.comment_id AND c.pull_id IS NOT NULL;
DELETE FROM events WHERE event_type IN ('pr_opened', 'pr_merged', 'pr_closed') AND pull_id IS NULL;

-- A hook of an organization covers many repositories, so a number alone names nothing. For a Run the number is its ID.
ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS subject_repo_id BIGINT,
    ADD COLUMN IF NOT EXISTS subject_kind    TEXT,
    ADD COLUMN IF NOT EXISTS subject_number  BIGINT;

WITH about AS MATERIALIZED (
    SELECT id, payload::jsonb AS p FROM webhook_deliveries
    WHERE subject_kind IS NULL
      AND event IN ('issues', 'pull_request', 'pull_request_review', 'issue_comment', 'workflow_run')
)
UPDATE webhook_deliveries d
SET subject_repo_id = (a.p->'repository'->>'id')::bigint,
    subject_kind    = CASE WHEN a.p ? 'issue' THEN 'issue' WHEN a.p ? 'pull_request' THEN 'pull' ELSE 'run' END,
    subject_number  = COALESCE(a.p->'issue'->>'number', a.p->'pull_request'->>'number', a.p->'workflow_run'->>'id')::bigint
FROM about a
WHERE a.id = d.id;
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_subject
    ON webhook_deliveries (subject_repo_id, subject_kind, subject_number) WHERE subject_kind IS NOT NULL;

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
        'auto_merge_disabled','followed','deployment_review','branch_invite','contributor_approved',
        'deletion_requested','deletion_approved','deletion_declined'
    ));
