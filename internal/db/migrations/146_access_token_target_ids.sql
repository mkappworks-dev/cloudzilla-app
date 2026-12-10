-- target_ids[i] is the id of what targets[i] named, comma-separated like targets; 0 covers nothing.
ALTER TABLE access_tokens ADD COLUMN IF NOT EXISTS target_ids TEXT NOT NULL DEFAULT '';

-- Existing tokens take the current holder of each name, unless it was created after the token and so can't be what
-- was picked. An older repository renamed or transferred onto the path since then can't be told apart.
UPDATE access_tokens t SET target_ids = (
  SELECT string_agg(COALESCE(
           CASE WHEN position('/' IN u.target) = 0 THEN
             (SELECT o.id FROM organizations o
               WHERE lower(o.name) = lower(u.target) AND o.created_at <= t.created_at
               ORDER BY o.name = u.target DESC LIMIT 1)
           ELSE
             (SELECT CASE WHEN r.created_at <= t.created_at THEN r.id END FROM repositories r
               WHERE lower(r.owner_name) = lower(split_part(u.target, '/', 1))
                 AND lower(r.name) = lower(split_part(u.target, '/', 2))
               ORDER BY r.deleted_at DESC NULLS FIRST LIMIT 1)
           END, 0)::text, ',' ORDER BY u.ord)
    FROM unnest(string_to_array(t.targets, ',')) WITH ORDINALITY AS u(target, ord)
) WHERE t.targets <> '';
