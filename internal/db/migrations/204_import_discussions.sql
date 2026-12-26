ALTER TABLE imports ADD COLUMN IF NOT EXISTS with_discussions BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE discussions ADD COLUMN IF NOT EXISTS imported_author_id BIGINT REFERENCES imported_authors(id);
ALTER TABLE discussion_replies ADD COLUMN IF NOT EXISTS imported_author_id BIGINT REFERENCES imported_authors(id);
CREATE INDEX IF NOT EXISTS idx_discussions_imported_author ON discussions(imported_author_id) WHERE imported_author_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_discussion_replies_imported_author ON discussion_replies(imported_author_id) WHERE imported_author_id IS NOT NULL;
