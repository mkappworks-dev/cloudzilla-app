ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS merge_queue BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS merge_queue_builds INT NOT NULL DEFAULT 3;
ALTER TABLE branch_protections ADD COLUMN IF NOT EXISTS merge_queue_timeout_minutes INT NOT NULL DEFAULT 60;

-- A rule can cover several branches, and each has its own queue.
CREATE TABLE IF NOT EXISTS merge_queues (
    id      BIGSERIAL PRIMARY KEY,
    repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    branch  TEXT   NOT NULL,
    UNIQUE (repo_id, branch)
);

-- The queue's order is the order of the ids.
CREATE TABLE IF NOT EXISTS merge_queue_entries (
    id          BIGSERIAL PRIMARY KEY,
    queue_id    BIGINT NOT NULL REFERENCES merge_queues(id) ON DELETE CASCADE,
    -- NULL once the account is gone, and then nobody's rights let the entry land.
    added_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    strategy    TEXT NOT NULL,
    message     TEXT NOT NULL DEFAULT '',
    auto        BOOLEAN NOT NULL DEFAULT FALSE,
    -- What the token that added it may write to; empty for everything its owner may.
    targets     TEXT[] NOT NULL DEFAULT '{}',
    -- The invite list that the person agreed to show private commits to, 0 for everybody, NULL for nobody.
    publish_to  BIGINT,
    -- Whether somebody who can write read the commits of a fork in it, so that their Workflows may run.
    runs_approved BOOLEAN NOT NULL DEFAULT FALSE,
    state       TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'testing', 'landing')),
    -- Why the entry waits or is held, for the page.
    note        TEXT NOT NULL DEFAULT '',
    base_sha    TEXT NOT NULL DEFAULT '',
    commit_sha  TEXT NOT NULL DEFAULT '',
    -- The commit whose checks count: commit_sha, or a head with the same files whose checks have passed.
    tested_sha  TEXT NOT NULL DEFAULT '',
    built_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_merge_queue_entries_queue ON merge_queue_entries (queue_id, id);
CREATE INDEX IF NOT EXISTS idx_merge_queue_entries_added_by ON merge_queue_entries (added_by) WHERE added_by IS NOT NULL;

-- The pull requests of an entry, the bottom of a stack first. The commits are those of the entry's queue commit.
CREATE TABLE IF NOT EXISTS merge_queue_entry_pulls (
    pull_id    BIGINT PRIMARY KEY REFERENCES pull_requests(id) ON DELETE CASCADE,
    entry_id   BIGINT NOT NULL REFERENCES merge_queue_entries(id) ON DELETE CASCADE,
    position   INT  NOT NULL,
    head_sha   TEXT NOT NULL,
    base_sha   TEXT NOT NULL DEFAULT '',
    result_sha TEXT NOT NULL DEFAULT '',
    message    TEXT NOT NULL DEFAULT '',
    UNIQUE (entry_id, position)
);

ALTER TABLE workflow_runs DROP CONSTRAINT IF EXISTS workflow_runs_event_check;
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_runs_event_check
    CHECK (event IN ('push', 'pull_request', 'workflow_dispatch', 'schedule', 'merge_group'));

ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'issue_comment','pr_comment',
    'issue_closed','issue_reopened',
    'pr_merged','pr_closed','pr_opened',
    'pr_review','mention','discussion_reply',
    'repo_transfer',
    'secret_alert','secret_allowed','token_revoked',
    'review_requested','assigned','run_failed','mirror_failed',
    'auto_merge_disabled','followed','deployment_review','branch_invite','contributor_approved',
    'deletion_requested','deletion_approved','deletion_declined','merge_queue_left'
));
