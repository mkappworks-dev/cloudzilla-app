# 09: Lock migrations, record each one atomically, and offer migrate-on-start

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/db/migrate.go:21-80` takes no advisory lock
- The migration and its `INSERT INTO schema_migrations` run as separate statements (`:70-76`)
- `docs/deployment.md:127-128`: the server never migrates, so each upgrade needs `cz-admin migrate` by hand

## User impact

Two concurrent migrate runs (replicas, an operator plus CI) race. A crash between applying and recording leaves the schema ahead of its record and the next run fails.

## What to build

- [x] `pg_advisory_lock` around the run
- [x] Each file and its record in one transaction
- [x] Opt-in `CZ_AUTO_MIGRATE` migrates at startup while holding the lock; documented in `docs/deployment.md`

## Comments

**Claude, 2026-12-11:** The key is `database.auto_migrate`, so its env override is `CZ_DATABASE_AUTO_MIGRATE` rather than
`CZ_AUTO_MIGRATE`: every other key lives under a section and maps to `CZ_<SECTION>_<KEY>`. The lock is keyed on
`current_schema()`, matching the scope of `schema_migrations`, so parallel test schemas don't serialize.
