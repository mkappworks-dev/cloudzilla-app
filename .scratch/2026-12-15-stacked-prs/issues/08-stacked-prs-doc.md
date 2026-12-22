# 08: Stacked pull requests subsystem doc

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 06, 07

Spec: [../spec.md](../spec.md) (Mocks and docs)

## What to build

- `docs/stacked-prs.md`: the model and invariant, joining, the restack engine, `stack_base_sha` and the cascade,
  merging through a member, closing, delete-on-merge order, approvals, auto-merge, permissions and scopes, events, and
  the `cz stack` loop. Link ADR 0012 and the area docs instead of repeating them.
- A `stacked-prs` line in the subsystem list in `CLAUDE.md`.
- `npm run fmt`.

## Acceptance criteria

- [ ] The doc matches the shipped behaviour of tickets 01–07
- [ ] `CLAUDE.md` links it
- [ ] `npm run fmt:check` passes
