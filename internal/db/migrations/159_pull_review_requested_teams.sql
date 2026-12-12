CREATE TABLE IF NOT EXISTS pull_review_requested_teams (
    pull_id      BIGINT      NOT NULL REFERENCES pull_requests(id) ON DELETE CASCADE,
    team_id      BIGINT      NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    requested_by BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (pull_id, team_id)
);

CREATE INDEX IF NOT EXISTS idx_pull_review_requested_teams_team ON pull_review_requested_teams (team_id);
