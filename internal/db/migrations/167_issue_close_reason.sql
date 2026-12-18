-- Copied from the latest closed event so lists can read it without joining issue_events. NULL while open.
ALTER TABLE issues
    ADD COLUMN IF NOT EXISTS close_reason TEXT;

UPDATE issues i
SET close_reason = COALESCE((
    SELECT e.reason FROM issue_events e
    WHERE e.issue_id = i.id AND e.event_type = 'closed'
    ORDER BY e.created_at DESC, e.id DESC
    LIMIT 1
), 'completed')
WHERE i.state = 'closed' AND i.close_reason IS NULL;
