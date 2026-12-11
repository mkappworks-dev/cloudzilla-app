# 12: CI: run with `-race`, build the `dev` tag, and round-trip a backup

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: gap · Effort: S · Evidence: verified

## Evidence

- `.github/workflows/ci.yml:115,185` run `go test` without `-race`
- `docs/dev-loop.md:67-73` and `docs/testing.md:21-24`: no `//go:build dev` file is compiled in CI
- `docs/testing.md:11-16`: the real `pg_dump`/`pg_restore` round trip has no CI coverage

## User impact

Races in limiters and workers ship unnoticed; a change can break `make dev` for everyone while CI is green; backup, the costliest path to get wrong, is never exercised.

## What to build

- [ ] `-race` on the no-DB test job
- [ ] `go build -tags dev ./... && go vet -tags dev ./...`
- [ ] A nightly or manual job runs the `internal/backup` tests against Postgres with real client tools
