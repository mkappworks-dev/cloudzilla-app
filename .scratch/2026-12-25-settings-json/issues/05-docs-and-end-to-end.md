# 05: Docs and an end-to-end check

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

- `docs/settings-file.md`: the format, defaults, limits, what is never in it, and unknown people. Linked from
  `CLAUDE.md`, `docs/access-control.md`, `docs/pr-merge.md` and `docs/ci.md`.
- A check on a real server with a scratch database: export from one repository, import into another, then push to a
  branch the imported rule protects.

## Acceptance criteria

- [ ] The example in the docs is parsed by a test
- [ ] The end-to-end check passes, and its result is in the PR
- [ ] Lint, unit and integration tests and `npm run fmt:check` pass
