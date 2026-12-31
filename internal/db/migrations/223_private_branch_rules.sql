-- Who has been the only one to push a branch since it was created. A row counts only while tip is the branch's commit, so a
-- move that nothing recorded, and a branch without a row, count as somebody else's.
-- user_id comes before repo_id because an insert locks the referenced rows in this order: see DECISION(lock-order).
CREATE TABLE IF NOT EXISTS branch_pushers (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    repo_id BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    branch  TEXT   NOT NULL,
    tip     TEXT   NOT NULL,
    PRIMARY KEY (repo_id, branch)
);
CREATE INDEX IF NOT EXISTS idx_branch_pushers_user ON branch_pushers (user_id);

-- When the event happened. delivered_at is when the first attempt ended, which can be much later. NULL in older rows.
ALTER TABLE webhook_deliveries ADD COLUMN IF NOT EXISTS queued_at TIMESTAMPTZ;
