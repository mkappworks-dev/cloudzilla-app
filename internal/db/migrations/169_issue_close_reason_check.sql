ALTER TABLE issues DROP CONSTRAINT IF EXISTS issues_close_reason_check;
ALTER TABLE issues
    ADD CONSTRAINT issues_close_reason_check CHECK (close_reason IN ('completed', 'not_planned'));
