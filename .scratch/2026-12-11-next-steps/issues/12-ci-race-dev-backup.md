# 12: CI: run with `-race`, build the `dev` tag, and round-trip a backup

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: gap · Effort: S · Evidence: verified

## Evidence

- `.github/workflows/ci.yml:115,185` run `go test` without `-race`
- `docs/dev-loop.md:67-73` and `docs/testing.md:21-24`: no `//go:build dev` file is compiled in CI
- `docs/testing.md:11-16`: the real `pg_dump`/`pg_restore` round trip has no CI coverage

## User impact

Races in limiters and workers ship unnoticed; a change can break `make dev` for everyone while CI is green; backup, the costliest path to get wrong, is never exercised.

## What to build

- [x] `-race` on the no-DB test job
- [x] `go build -tags dev ./... && go vet -tags dev ./...`
- [ ] ~~A nightly or manual job runs the `internal/backup` tests against Postgres with real client tools~~

## Comments

**Claude, 2026-12-11:** `go vet -tags dev ./...` fails on `main` with or without the tag (unkeyed struct literals in
generated `notifications_templ.go`), so the dev build is vetted by a second golangci-lint run with `--build-tags dev`,
which applies the repo's lint config. `go test -race ./...` with no database was clean locally. The real round trips
passed locally against Postgres 18.6 tools.

**Claude, 2026-12-11:** The maintainer dropped the nightly backup round-trip job; the round trips stay local-only, as
`docs/testing.md` says.
