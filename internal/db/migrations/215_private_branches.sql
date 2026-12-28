CREATE TABLE IF NOT EXISTS invite_lists (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id    BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    created_by BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_invite_lists_repo ON invite_lists (repo_id);
CREATE INDEX IF NOT EXISTS idx_invite_lists_creator ON invite_lists (created_by);

CREATE TABLE IF NOT EXISTS invite_list_members (
    list_id    BIGINT      NOT NULL REFERENCES invite_lists(id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    invited_by BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (list_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_invite_list_members_user ON invite_list_members (user_id);

-- Every reference to a list below has no ON DELETE action on purpose: clearing it would make what it hides visible.
CREATE TABLE IF NOT EXISTS private_branches (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id    BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    list_id    BIGINT      NOT NULL REFERENCES invite_lists(id),
    created_by BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS private_branches_live_name_key ON private_branches (repo_id, name) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_private_branches_list ON private_branches (list_id);

ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS head_list_id BIGINT REFERENCES invite_lists(id);
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS base_list_id BIGINT REFERENCES invite_lists(id);
CREATE INDEX IF NOT EXISTS idx_pull_requests_head_list ON pull_requests (head_list_id) WHERE head_list_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_pull_requests_base_list ON pull_requests (base_list_id) WHERE base_list_id IS NOT NULL;

-- Who turned auto-merge on agreed to show private commits to this invite list, or to everybody when it is 0.
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS auto_merge_publish_to BIGINT;

-- The heads a pull request had before a push replaced them, written by the server only: a review's SHAs come from the
-- client, so they can't decide which commits a reader may open.
CREATE TABLE IF NOT EXISTS pull_earlier_heads (
    pull_id BIGINT NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    sha     TEXT   NOT NULL,
    PRIMARY KEY (pull_id, sha)
);

ALTER TABLE workflow_runs ADD COLUMN IF NOT EXISTS list_id BIGINT REFERENCES invite_lists(id);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_list ON workflow_runs (list_id) WHERE list_id IS NOT NULL;

ALTER TABLE secret_scan_locations ADD COLUMN IF NOT EXISTS list_id BIGINT REFERENCES invite_lists(id);
CREATE INDEX IF NOT EXISTS idx_secret_scan_locations_list ON secret_scan_locations (list_id) WHERE list_id IS NOT NULL;
ALTER TABLE secret_scan_events ADD COLUMN IF NOT EXISTS list_id BIGINT REFERENCES invite_lists(id);
CREATE INDEX IF NOT EXISTS idx_secret_scan_events_list ON secret_scan_events (list_id) WHERE list_id IS NOT NULL;

-- Set by the first private branch and never cleared: its commits stay stored after the branch is gone.
ALTER TABLE repositories ADD COLUMN IF NOT EXISTS private_refs_since TIMESTAMPTZ;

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
        'auto_merge_disabled','followed','deployment_review','branch_invite'
    ));
