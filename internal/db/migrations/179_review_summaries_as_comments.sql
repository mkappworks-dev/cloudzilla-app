ALTER TABLE comments
    ADD COLUMN IF NOT EXISTS review_id BIGINT REFERENCES pull_reviews(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS review_state TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_comments_review ON comments(review_id) WHERE review_id IS NOT NULL;

-- Only a request for changes can be dismissed. created_at must equal the review's date: that is what marks a summary as
-- its review's current one.
INSERT INTO comments (repo_id, pull_id, author_id, author_name, body, review_id, review_state, created_at, updated_at)
SELECT r.repo_id, r.pull_id, r.author_id, r.author_name, r.body, r.id,
       CASE r.state WHEN 'dismissed' THEN 'changes_requested' ELSE r.state END,
       COALESCE(r.submitted_at, r.created_at), COALESCE(r.submitted_at, r.created_at)
  FROM pull_reviews r
 WHERE r.state <> 'requested' AND r.body ~ '\S'
   AND NOT EXISTS (SELECT 1 FROM comments c WHERE c.review_id = r.id);
