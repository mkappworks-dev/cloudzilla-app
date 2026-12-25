# 08: Docs, ADR and an end-to-end run

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 06, 07

Spec: [../spec.md](../spec.md) (Mocks and docs, Testing Decisions)

## What to build

- A full pass over the docs the spec lists, the ADR and the glossary.
- One run against real Docker on a scratch database: build, approval, deploy with an environment secret, a rejection, a
  timer. Evidence goes in the PR.
- After `tech/roadmap-regroup` merges and main is brought in: tick `docs/roadmap/streams/04-ci-environments.md` and set
  it to `done`.

## Files

- `docs/ci.md`, `docs/access-control.md`, `docs/notifications.md`, `docs/adr/0014-*.md`, `GLOSSARY.md`, `CLAUDE.md`

## Acceptance criteria

- [ ] No doc still lists `environment` as not supported
- [ ] Lint, unit and integration tests pass
- [ ] The end-to-end run matches the docs
- [ ] The roadmap page is ticked
