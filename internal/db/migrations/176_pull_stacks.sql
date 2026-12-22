-- A Stack is a chain of open pull requests, each based on the head branch of the one below (ADR 0012). SET NULL, not
-- CASCADE: deleting a Stack row leaves its pull requests open and unstacked.
CREATE TABLE IF NOT EXISTS pull_stacks (
    id         BIGSERIAL PRIMARY KEY,
    repo_id    BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS pull_stacks_repo_id_idx ON pull_stacks (repo_id);

ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS stack_id BIGINT REFERENCES pull_stacks(id) ON DELETE SET NULL;
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS stack_position INT;
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS stack_base_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS needs_restack BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE pull_requests ADD COLUMN IF NOT EXISTS restack_reason TEXT NOT NULL DEFAULT '';
-- Deferred so a member leaving the Stack can shift the positions above it down in one transaction.
ALTER TABLE pull_requests DROP CONSTRAINT IF EXISTS pull_requests_stack_position_key;
ALTER TABLE pull_requests ADD CONSTRAINT pull_requests_stack_position_key UNIQUE (stack_id, stack_position)
    DEFERRABLE INITIALLY DEFERRED;
