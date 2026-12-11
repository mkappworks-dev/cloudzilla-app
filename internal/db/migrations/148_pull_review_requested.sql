ALTER TABLE pull_reviews DROP CONSTRAINT pull_reviews_state_check;
UPDATE pull_reviews SET state = 'requested' WHERE state = 'pending';
ALTER TABLE pull_reviews ADD CONSTRAINT pull_reviews_state_check
    CHECK (state IN ('approved', 'changes_requested', 'commented', 'requested', 'dismissed'));
