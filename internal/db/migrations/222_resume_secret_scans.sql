-- claim numbers each claim of a row, so a server that lost its lease cannot write over the one that took it.
ALTER TABLE repo_secret_scans
    ADD COLUMN IF NOT EXISTS scan_position JSONB,
    ADD COLUMN IF NOT EXISTS rescan        BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS claim         BIGINT NOT NULL DEFAULT 0;

-- Until now a scan that reached a limit finished as incomplete, with the rest of the history unread.
UPDATE repo_secret_scans SET state = 'pending' WHERE state = 'done' AND incomplete;
