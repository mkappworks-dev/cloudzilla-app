-- One row per person per repository. login and host are shown as they were at the source.
CREATE TABLE IF NOT EXISTS imported_authors (
  id           BIGSERIAL PRIMARY KEY,
  repo_id      BIGINT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
  host         TEXT NOT NULL,
  account_id   TEXT NOT NULL,
  login        TEXT NOT NULL,
  offered_to   BIGINT REFERENCES users(id) ON DELETE SET NULL,
  claimed_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
  claimed_at   TIMESTAMPTZ,
  dismissed_at TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (repo_id, host, account_id)
);
CREATE INDEX IF NOT EXISTS idx_imported_authors_offered ON imported_authors(offered_to) WHERE offered_to IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_imported_authors_claimed ON imported_authors(claimed_by) WHERE claimed_by IS NOT NULL;

-- Without the partial indexes, deleting a repository would scan every one of these tables once per imported author.
DO $$
DECLARE t TEXT;
BEGIN
  FOREACH t IN ARRAY ARRAY['issues', 'pull_requests', 'comments', 'pull_reviews', 'pull_line_comments',
                           'pull_review_threads', 'issue_events', 'pull_events', 'releases'] LOOP
    EXECUTE format('ALTER TABLE %I ADD COLUMN IF NOT EXISTS imported_author_id BIGINT REFERENCES imported_authors(id)', t);
    EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I(imported_author_id) WHERE imported_author_id IS NOT NULL',
                   'idx_' || t || '_imported_author', t);
  END LOOP;
END $$;
