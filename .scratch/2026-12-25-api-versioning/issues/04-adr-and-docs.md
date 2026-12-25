# 04: Compatibility and deprecation ADR, and the docs

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03

Spec: [../spec.md](../spec.md) (The ADR, The aliases; decision 3)

## What to build

- ADR 0016 with the compatibility rule and the deprecation policy.
- Every API path in `docs/` and `CLAUDE.md` under `/api/v1`, the runner's excepted, and one section on versions and
  aliases in `docs/api-reference.md`.
- The stream's page ticked and set to `done`.

## Files

- `docs/adr/0016-*.md`, `docs/`, `CLAUDE.md`, `docs/roadmap/streams/05-api-versioning.md`

## Acceptance criteria

- [ ] The ADR covers API fields, config keys and Workflow keys
- [ ] No doc shows an unversioned API path except where it explains the aliases or the runner
- [ ] `npm run fmt:check` passes
