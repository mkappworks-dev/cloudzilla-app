CREATE TABLE IF NOT EXISTS symbol_files (
    repo_id  BIGINT  NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    blob     BYTEA   NOT NULL,
    language TEXT    NOT NULL,
    version  INTEGER NOT NULL,
    used_on  DATE    NOT NULL DEFAULT CURRENT_DATE,
    skipped  BOOLEAN NOT NULL DEFAULT FALSE,
    defines  BIGINT[] NOT NULL DEFAULT '{}',
    uses     BIGINT[] NOT NULL DEFAULT '{}',
    data     BYTEA   NOT NULL DEFAULT '',
    PRIMARY KEY (repo_id, blob, language)
) WITH (fillfactor = 90);

ALTER TABLE symbol_files ALTER COLUMN data SET STORAGE EXTERNAL;

CREATE INDEX IF NOT EXISTS idx_symbol_files_defines ON symbol_files USING GIN (defines);
CREATE INDEX IF NOT EXISTS idx_symbol_files_uses ON symbol_files USING GIN (uses);

ALTER TABLE repositories ADD COLUMN IF NOT EXISTS allow_code_navigation BOOLEAN NOT NULL DEFAULT TRUE;

INSERT INTO site_settings (key, value) VALUES ('code_navigation', 'true') ON CONFLICT DO NOTHING;
