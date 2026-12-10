-- cidr is the canonical masked prefix (service.ParseAllowlistRule), so the unique index catches a rule typed two ways.
CREATE TABLE IF NOT EXISTS ip_allowlists (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    cidr       TEXT NOT NULL,
    label      TEXT NOT NULL DEFAULT '',
    enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS ip_allowlists_cidr ON ip_allowlists (cidr);
