# 03: Search a commit

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md)

## What to build

- The service method, its limits, the partial answer during a build and the folder answer.
- The route, its rate limit and its fragment.

## Acceptance criteria

- [x] A name on a hidden branch gives no row, count or "more"
- [x] A hidden and a missing commit answer the same, byte for byte
- [x] 404 when any of the three switches is off
- [x] A search that takes too long stops in the database too
