-- Existing rows stay unpinned ("not checked") until the repository's next push re-parses its manifests.
ALTER TABLE repo_dependencies ADD COLUMN IF NOT EXISTS pinned BOOLEAN NOT NULL DEFAULT FALSE;
