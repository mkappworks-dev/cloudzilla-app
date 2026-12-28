-- No row means the defaults: everyone who can read, except that discussions need write access.
CREATE TABLE IF NOT EXISTS repo_contribution_levels (
    repo_id       BIGINT      PRIMARY KEY REFERENCES repositories(id) ON DELETE CASCADE,
    pull_requests TEXT        NOT NULL DEFAULT 'everyone' CHECK (pull_requests IN ('everyone', 'approved', 'writers')),
    issues        TEXT        NOT NULL DEFAULT 'everyone' CHECK (issues IN ('everyone', 'approved', 'writers')),
    discussions   TEXT        NOT NULL DEFAULT 'writers' CHECK (discussions IN ('everyone', 'approved', 'writers')),
    comments      TEXT        NOT NULL DEFAULT 'everyone' CHECK (comments IN ('everyone', 'approved', 'writers')),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Not tied to the levels: the list outlives a day when no level uses it.
CREATE TABLE IF NOT EXISTS repo_approved_contributors (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id    BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    user_id    BIGINT      REFERENCES users(id) ON DELETE CASCADE,
    team_id    BIGINT      REFERENCES teams(id) ON DELETE CASCADE,
    added_by   BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((user_id IS NULL) <> (team_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_approved_contributors_user ON repo_approved_contributors (repo_id, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_approved_contributors_team ON repo_approved_contributors (repo_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_approved_contributors_user_id ON repo_approved_contributors (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_approved_contributors_team_id ON repo_approved_contributors (team_id) WHERE team_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS repo_bans (
    repo_id    BIGINT      NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    banned_by  BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (repo_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_repo_bans_user_id ON repo_bans (user_id);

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
        'auto_merge_disabled','followed','deployment_review','branch_invite','contributor_approved'
    ));
