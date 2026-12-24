-- The bot is who a Workflow token acts as. Like the ghost (089) it has no password or linked identity, and lookups by
-- name or email skip it. An existing account with its name keeps it; the bot then takes the next free one.
DO $$
DECLARE
  base  CONSTANT TEXT := 'cloudzilla-actions';
  uname TEXT := base;
  n     INT  := 1;
  bid   BIGINT;
BEGIN
  IF to_regprocedure('actions_bot_user_id()') IS NOT NULL THEN
    RETURN;
  END IF;

  WHILE EXISTS (SELECT 1 FROM users WHERE lower(username) = uname OR lower(email) = uname || '@actions.invalid')
     OR EXISTS (SELECT 1 FROM organizations WHERE lower(name) = uname) LOOP
    n := n + 1;
    uname := base || n;
  END LOOP;

  INSERT INTO users (username, email, password_hash, name, bio, email_notifications)
  VALUES (uname, uname || '@actions.invalid', '', 'Cloudzilla Actions', 'Acts for workflow jobs.', FALSE)
  RETURNING id INTO bid;

  -- A constant, so it is IMMUTABLE, as ghost_user_id() is.
  EXECUTE format('CREATE FUNCTION actions_bot_user_id() RETURNS BIGINT LANGUAGE sql IMMUTABLE PARALLEL SAFE AS %L',
                 format('SELECT %s::bigint', bid));
END $$;

CREATE OR REPLACE FUNCTION users_keep_actions_bot() RETURNS trigger AS $$
BEGIN
  IF OLD.id = actions_bot_user_id() THEN
    RAISE EXCEPTION 'the actions bot acts for workflow jobs and cannot be deleted';
  END IF;
  RETURN OLD;
END $$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS users_keep_actions_bot ON users;
CREATE TRIGGER users_keep_actions_bot
  BEFORE DELETE ON users
  FOR EACH ROW EXECUTE FUNCTION users_keep_actions_bot();

-- Only the hash is kept; it stops matching once the Job leaves 'running'.
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS workflow_token_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_jobs ADD COLUMN IF NOT EXISTS permissions JSONB NOT NULL DEFAULT '{}';
CREATE INDEX IF NOT EXISTS idx_workflow_jobs_workflow_token ON workflow_jobs(workflow_token_hash) WHERE workflow_token_hash <> '';
