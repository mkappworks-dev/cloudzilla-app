-- A push that verifies a pointer stamps its link, so a prune whose grace window ends between the check and the ref
-- update leaves the link alone. NULL until a push first references the link; the grace runs from the later of this and
-- created_at.
ALTER TABLE lfs_objects ADD COLUMN IF NOT EXISTS last_referenced_at TIMESTAMPTZ;
