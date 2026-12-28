# 03: Search a commit

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md)

## What to build

- The service method, its limits, the partial answer during a build and the folder answer.
- The route, its rate limit and its fragment.

## Acceptance criteria

- [ ] A name on a hidden branch gives no row, count or "more"
- [ ] A hidden and a missing commit answer the same, byte for byte
- [ ] 404 when any of the three switches is off
- [ ] A search that takes too long stops in the database too
