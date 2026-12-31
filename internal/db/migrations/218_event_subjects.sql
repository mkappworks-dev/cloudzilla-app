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
-- The best match has the same text, or else was written up to a minute before, and is then the nearest in time, and the
-- lowest id. Each is an index lookup: a join of all pairs grows with the square of a person's comments on a subject.
-- The keys are single columns, so that no index fits a lookup only in part, which would read a whole conversation.
CREATE TEMP TABLE old_comment_events ON COMMIT DROP AS
SELECT ev.id, ev.created_at, t.thread, t.thread || ' ' || btrim(left(ev.payload->>'body', 280), E' \t\r\n') AS same_text
FROM events ev
LEFT JOIN pull_requests p
    ON ev.payload->>'kind' = 'pull' AND p.repo_id = ev.repo_id AND p.number::text = ev.payload->>'number'
CROSS JOIN LATERAL (
    SELECT COALESCE('pull ' || p.id, 'issue ' || ev.issue_id) || ' by ' || ev.actor_id AS thread) t
WHERE ev.event_type = 'comment' AND ev.comment_id IS NULL AND t.thread IS NOT NULL;

CREATE TEMP TABLE old_comments ON COMMIT DROP AS
SELECT c.id, c.created_at, t.thread,
       t.thread || ' ' || btrim(left(btrim(c.body, E' \t\r\n'), 280), E' \t\r\n') AS same_text
FROM comments c
CROSS JOIN LATERAL (
    SELECT COALESCE('pull ' || c.pull_id, 'issue ' || c.issue_id) || ' by ' || c.author_id AS thread) t
WHERE c.deleted_at IS NULL AND c.review_state = ''
  AND NOT EXISTS (SELECT 1 FROM events done WHERE done.comment_id = c.id);

CREATE INDEX ON old_comment_events (same_text, created_at DESC, id);
CREATE INDEX ON old_comment_events (same_text, created_at, id);
CREATE INDEX ON old_comment_events (thread, created_at, id);
CREATE INDEX ON old_comments (same_text, created_at DESC, id);
CREATE INDEX ON old_comments (same_text, created_at, id);
CREATE INDEX ON old_comments (thread, created_at DESC, id);
ANALYZE old_comment_events, old_comments;

CREATE TEMP TABLE best_comment ON COMMIT DROP AS
SELECT ev.id AS event_id, COALESCE(same.id, close.id) AS comment_id
FROM old_comment_events ev
LEFT JOIN LATERAL (
    SELECT id FROM (
        (SELECT c.id, ev.created_at - c.created_at AS apart FROM old_comments c
         WHERE c.same_text = ev.same_text AND c.created_at <= ev.created_at
         ORDER BY c.created_at DESC, c.id LIMIT 1)
        UNION ALL
        (SELECT c.id, c.created_at - ev.created_at FROM old_comments c
         WHERE c.same_text = ev.same_text AND c.created_at > ev.created_at
         ORDER BY c.created_at, c.id LIMIT 1)) near
    ORDER BY apart, id LIMIT 1) same ON TRUE
LEFT JOIN LATERAL (
    SELECT c.id FROM old_comments c
    WHERE c.thread = ev.thread AND c.created_at BETWEEN ev.created_at - INTERVAL '1 minute' AND ev.created_at
    ORDER BY c.created_at DESC, c.id LIMIT 1) close ON TRUE;

CREATE TEMP TABLE best_event ON COMMIT DROP AS
SELECT c.id AS comment_id, COALESCE(same.id, close.id) AS event_id
FROM old_comments c
LEFT JOIN LATERAL (
    SELECT id FROM (
        (SELECT ev.id, c.created_at - ev.created_at AS apart FROM old_comment_events ev
         WHERE ev.same_text = c.same_text AND ev.created_at <= c.created_at
         ORDER BY ev.created_at DESC, ev.id LIMIT 1)
        UNION ALL
        (SELECT ev.id, ev.created_at - c.created_at FROM old_comment_events ev
         WHERE ev.same_text = c.same_text AND ev.created_at > c.created_at
         ORDER BY ev.created_at, ev.id LIMIT 1)) near
    ORDER BY apart, id LIMIT 1) same ON TRUE
LEFT JOIN LATERAL (
    SELECT ev.id FROM old_comment_events ev
    WHERE ev.thread = c.thread AND ev.created_at BETWEEN c.created_at AND c.created_at + INTERVAL '1 minute'
    ORDER BY ev.created_at, ev.id LIMIT 1) close ON TRUE;

ANALYZE best_comment, best_event;

UPDATE events e SET comment_id = b.comment_id
FROM best_comment b JOIN best_event USING (event_id, comment_id)
WHERE e.id = b.event_id;

DELETE FROM events
WHERE event_type = 'comment' AND comment_id IS NULL
   OR event_type IN ('issue_opened', 'issue_closed') AND issue_id IS NULL;

UPDATE events SET payload = payload - 'body' WHERE event_type = 'comment' AND payload ? 'body';
