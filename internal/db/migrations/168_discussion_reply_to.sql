-- parent_id is always a thread's top-level reply; reply_to_id keeps the reply actually answered, for "replied to".
ALTER TABLE discussion_replies
    ADD COLUMN IF NOT EXISTS reply_to_id BIGINT REFERENCES discussion_replies(id) ON DELETE SET NULL;

-- Threads are one level deep: lift rows written before that rule under their root, remembering the old parent.
WITH RECURSIVE chain AS (
    SELECT id, parent_id AS root, parent_id AS old_parent
    FROM discussion_replies c
    WHERE parent_id IS NOT NULL
      AND EXISTS (SELECT 1 FROM discussion_replies p WHERE p.id = c.parent_id AND p.parent_id IS NOT NULL)
  UNION ALL
    SELECT chain.id, p.parent_id, chain.old_parent
    FROM chain JOIN discussion_replies p ON p.id = chain.root
    WHERE p.parent_id IS NOT NULL
)
UPDATE discussion_replies r
SET parent_id = chain.root, reply_to_id = chain.old_parent
FROM chain
WHERE r.id = chain.id
  AND NOT EXISTS (SELECT 1 FROM discussion_replies p WHERE p.id = chain.root AND p.parent_id IS NOT NULL);
