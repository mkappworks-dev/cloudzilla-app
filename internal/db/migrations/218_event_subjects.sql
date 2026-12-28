ALTER TABLE events
    ADD COLUMN IF NOT EXISTS issue_id   BIGINT REFERENCES issues(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS comment_id BIGINT REFERENCES comments(id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS idx_events_issue ON events(issue_id) WHERE issue_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_events_comment ON events(comment_id) WHERE comment_id IS NOT NULL;

UPDATE events e SET issue_id = i.id
FROM issues i
WHERE e.issue_id IS NULL
  AND i.repo_id = e.repo_id AND i.number::text = e.payload->>'number'
  AND (e.event_type IN ('issue_opened', 'issue_closed')
       OR e.event_type = 'comment' AND e.payload->>'kind' = 'issue');

-- The old rows name no comment. Each was written moments after one by the same person on the same subject, with a copy of
-- its text. A pair counts only when each is the other's best match, so the event of a deleted comment takes no other's.
WITH pairs AS (
    SELECT ev.id AS event_id, c.id AS comment_id, t.same_text, ABS(EXTRACT(EPOCH FROM ev.created_at - c.created_at)) AS apart
    FROM events ev
    LEFT JOIN pull_requests p ON ev.payload->>'kind' = 'pull' AND p.repo_id = ev.repo_id AND p.number::text = ev.payload->>'number'
    JOIN comments c ON (c.issue_id = ev.issue_id OR c.pull_id = p.id)
        AND c.author_id = ev.actor_id AND c.deleted_at IS NULL AND c.review_state = ''
    CROSS JOIN LATERAL (
        SELECT COALESCE(btrim(left(ev.payload->>'body', 280), E' \t\r\n')
                      = btrim(left(btrim(c.body, E' \t\r\n'), 280), E' \t\r\n'), FALSE) AS same_text) t
    WHERE ev.event_type = 'comment' AND ev.comment_id IS NULL
      AND NOT EXISTS (SELECT 1 FROM events done WHERE done.comment_id = c.id)
      AND (t.same_text OR c.created_at BETWEEN ev.created_at - INTERVAL '1 minute' AND ev.created_at)
), ranked AS (
    SELECT event_id, comment_id,
           row_number() OVER (PARTITION BY event_id ORDER BY same_text DESC, apart, comment_id) AS for_event,
           row_number() OVER (PARTITION BY comment_id ORDER BY same_text DESC, apart, event_id) AS for_comment
    FROM pairs
)
UPDATE events e SET comment_id = r.comment_id
FROM ranked r
WHERE e.id = r.event_id AND r.for_event = 1 AND r.for_comment = 1;

DELETE FROM events
WHERE event_type = 'comment' AND comment_id IS NULL
   OR event_type IN ('issue_opened', 'issue_closed') AND issue_id IS NULL;

UPDATE events SET payload = payload - 'body' WHERE event_type = 'comment' AND payload ? 'body';
