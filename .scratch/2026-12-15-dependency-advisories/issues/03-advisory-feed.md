# Advisory store and `cz-admin advisories`

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: none

See [spec](../spec.md).

## What to build

Load OSV advisories into Postgres from an offline feed. Nothing reads them yet.

- Migration (next free number): `advisories (id BIGINT identity PK, osv_id TEXT UNIQUE NOT NULL, summary TEXT,
  severity TEXT NOT NULL CHECK in low|moderate|high|critical|unknown, published_at, modified_at)`;
  `advisory_affected (id, advisory_id REFERENCES advisories ON DELETE CASCADE, package_mgr TEXT, package TEXT,
  ranges JSONB, versions TEXT[])` indexed on `(package_mgr, package)`; `advisory_feeds (package_mgr TEXT PK, synced_at
  TIMESTAMPTZ, advisory_count INT, source TEXT)`.
- Model in `internal/model/advisory.go`; `AdvisoryStore` wired into `Stores`; `AdvisoryService` wired into `Services`.
- An OSV parser (`internal/advisory` or `internal/service/advisory_osv.go`): reads one OSV JSON document; maps the
  ecosystem per the spec; skips `withdrawn` and GIT-only `affected` entries; maps severity from
  `database_specific.severity`; keeps `SEMVER` and `ECOSYSTEM` ranges and `versions`; `pip` names normalised on the way in.
- `cz-admin advisories sync --from <dir|zip|https-url>`: a directory of OSV JSON, a zip, or an `https` URL of a zip.
  Each ecosystem found replaces that ecosystem's rows in one transaction and updates `advisory_feeds`. It prints counts
  per ecosystem: loaded, skipped (withdrawn, GIT-only, unsupported ecosystem). A malformed document is skipped and
  counted, and does not abort the sync. A URL is fetched by the command with a timeout and a size cap.
- `cz-admin advisories status`: per ecosystem, advisory count, `synced_at` and source.
- `AdvisoryService.FeedStatus(ctx)` returns the `advisory_feeds` rows for the page and its tests.
- `docs/dependency-advisories.md` "Advisory feed" section (offline-first, how to carry a dump into an air-gapped
  install, the replace-per-ecosystem rule); `docs/configuration.md` CLI section; `CLAUDE.md` subsystem list; GLOSSARY
  terms **Advisory** and **Advisory feed**.
- `advisories.stale_after` config key (default `720h`) with env mapping, validation and docs row.

## Acceptance criteria

- [x] Migration, model, store and service wired through `Stores` and `Services`
- [x] The parser handles a fixture of each of the five ecosystems, a withdrawn advisory and a GIT-only one
- [x] `sync` from a directory, a zip and a URL (an `httptest` server) loads the same rows
- [x] A second sync of one ecosystem replaces it and leaves the others alone, atomically
- [x] `status` lists counts and times; a bad document is counted, not fatal
- [x] Integration test against `TEST_DATABASE_DSN` for the store; unit tests for the parser
- [x] `docs/dependency-advisories.md`, `docs/configuration.md`, `CLAUDE.md` and `GLOSSARY.md` updated

## Comments

Claude, 2026-12-15: The parser, the input reader and the service live in `internal/service/advisory_osv.go`,
`advisory_source.go` and `advisory_service.go`. `--from` also accepts a single `.json` file and walks `.zip` files inside
a directory, so a folder of per-ecosystem `all.zip` dumps loads in one run. The URL cap is 1 GiB with a 15-minute
timeout, and each document is capped at 16 MiB. The store integration tests run from `internal/service` on a fresh
schema, because the advisory tables are global and other packages' tests share the test database.
