ALTER TABLE imports ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
ALTER TABLE imports ADD COLUMN IF NOT EXISTS seen_at TIMESTAMPTZ;
UPDATE imports SET started_at = created_at WHERE created_at < started_at;
