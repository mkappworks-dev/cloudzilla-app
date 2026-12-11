# 09: Lock migrations, record each one atomically, and offer migrate-on-start

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/db/migrate.go:21-80` takes no advisory lock
- The migration and its `INSERT INTO schema_migrations` run as separate statements (`:70-76`)
- `docs/deployment.md:127-128`: the server never migrates, so each upgrade needs `cz-admin migrate` by hand

## User impact

Two concurrent migrate runs (replicas, an operator plus CI) race. A crash between applying and recording leaves the schema ahead of its record and the next run fails.

## What to build

- [ ] `pg_advisory_lock` around the run
- [ ] Each file and its record in one transaction
- [ ] Opt-in `CZ_AUTO_MIGRATE` migrates at startup while holding the lock; documented in `docs/deployment.md`
