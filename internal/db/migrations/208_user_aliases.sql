-- A name a user used to have. Rows point at a user, never at another alias, so a chain of renames stays flat. Until
-- held_until nobody else can take the name; a row whose user is gone is only that hold.
CREATE TABLE IF NOT EXISTS user_aliases (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    name        TEXT        NOT NULL,
    held_until  TIMESTAMPTZ NOT NULL,
    redirects   BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_aliases_name ON user_aliases (lower(name));
CREATE INDEX IF NOT EXISTS idx_user_aliases_user ON user_aliases (user_id);

-- Written before an owner's directory moves and deleted by the transaction that renames the owner, so a row found at
-- startup means the rename never committed and the directory goes back.
CREATE TABLE IF NOT EXISTS owner_moves (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    from_name   TEXT        NOT NULL,
    to_name     TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- Two pending moves to one name would leave startup unable to tell whose directory is there.
CREATE UNIQUE INDEX IF NOT EXISTS owner_moves_to_name_idx ON owner_moves (lower(to_name));

-- A create or fork writes the directory after its row is committed. Until this passes, the owner can't be renamed.
ALTER TABLE repositories ADD COLUMN IF NOT EXISTS filling_until TIMESTAMPTZ;

CREATE OR REPLACE FUNCTION users_owner_name_free() RETURNS trigger AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtext('owner_name'), hashtext(NEW.username));
  IF EXISTS (SELECT 1 FROM organizations WHERE name = NEW.username) THEN
    RAISE EXCEPTION 'name "%" is taken by an organization', NEW.username
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'owner_name_taken';
  END IF;
  IF EXISTS (SELECT 1 FROM user_aliases WHERE lower(name) = lower(NEW.username) AND held_until > NOW()
             AND user_id IS DISTINCT FROM NEW.id) THEN
    RAISE EXCEPTION 'name "%" is held after a rename', NEW.username
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'owner_name_taken';
  END IF;
  DELETE FROM user_aliases WHERE lower(name) = lower(NEW.username);
  DELETE FROM org_aliases WHERE lower(name) = lower(NEW.username);
  DELETE FROM repo_aliases WHERE lower(owner_name) = lower(NEW.username)
    AND repo_id NOT IN (SELECT id FROM repositories WHERE owner_id = NEW.id);
  RETURN NEW;
END $$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION organizations_owner_name_free() RETURNS trigger AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtext('owner_name'), hashtext(NEW.name));
  IF EXISTS (SELECT 1 FROM users WHERE username = NEW.name) THEN
    RAISE EXCEPTION 'name "%" is taken by a user', NEW.name
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'owner_name_taken';
  END IF;
  IF EXISTS (SELECT 1 FROM user_aliases WHERE lower(name) = lower(NEW.name) AND held_until > NOW()) THEN
    RAISE EXCEPTION 'name "%" is held after a rename', NEW.name
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'owner_name_taken';
  END IF;
  DELETE FROM user_aliases WHERE lower(name) = lower(NEW.name);
  DELETE FROM org_aliases WHERE lower(name) = lower(NEW.name);
  DELETE FROM repo_aliases WHERE lower(owner_name) = lower(NEW.name)
    AND repo_id NOT IN (SELECT id FROM repositories WHERE org_id = NEW.id);
  RETURN NEW;
END $$ LANGUAGE plpgsql;
