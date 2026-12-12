ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS allow_fast_forward BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS allow_merge_commit BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS allow_squash_merge BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS allow_rebase_merge BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS delete_branch_on_merge BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE pull_requests DROP CONSTRAINT IF EXISTS pull_requests_auto_merge_strategy_check;
ALTER TABLE pull_requests
    ADD CONSTRAINT pull_requests_auto_merge_strategy_check
    CHECK (auto_merge_strategy IN ('ff', 'merge', 'squash', 'rebase'));
