-- The requester owned nothing and passed only through admin mode, which the recipient's request can't see. An owner
-- change deletes the row, so no owner is kept here.
ALTER TABLE repo_transfers ADD COLUMN IF NOT EXISTS by_admin BOOLEAN NOT NULL DEFAULT false;
