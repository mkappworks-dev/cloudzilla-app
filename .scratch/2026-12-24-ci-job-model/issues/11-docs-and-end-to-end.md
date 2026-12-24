# 11: Docs pass, ADRs, real Docker run and review

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 03, 06, 08, 09, 10

Spec: [../spec.md](../spec.md) (Docs, Testing Decisions)

## What to build

- ADR 0013: the Workflow token's identity, ceilings and closed table. ADR 0004: `cache:` as the second extension.
- `GLOSSARY.md`: Service, Output, Workflow token, Cache. `CLAUDE.md` and `api-reference.md` where they name CI limits or
  tokens. Re-read `docs/ci.md` as a whole.
- The real Docker run from Testing Decisions, on a scratch database, with its evidence kept for the PR body.
- `make lint`, `npm run fmt:check`, `go test ./...` and the integration tests. A subagent reviews the full diff against
  this spec; fix what it finds.
- Tick `docs/roadmap/streams/02-ci-job-model.md`, set its Status to `done`, and set the spec's Status to `done`.

## Files

- `docs/`, `GLOSSARY.md`, `docs/adr/`, `docs/roadmap/streams/02-ci-job-model.md`

## Acceptance criteria

- [ ] Every case of the real Docker run passes, or is reported
- [ ] No doc still says that Steps get no token, or that `services`, `outputs`, `defaults` or `permissions` are unsupported
- [ ] Lint, format, unit and integration runs are green
- [ ] Review findings are fixed or answered in this ticket
- [ ] Stream page and spec are `done`
