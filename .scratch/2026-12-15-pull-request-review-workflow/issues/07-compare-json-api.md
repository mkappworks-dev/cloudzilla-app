# 07: Fork heads in the compare JSON API

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Cross-fork compare, Route)

## What to build

- `GET /api/repos/{o}/{r}/compare/{base}...{owner}/{name}:{branch}` accepts a fork head, with the access and network
  rules of ticket 05 (404 for an unavailable head, 422 outside the network), through `CodeService.Compare`'s
  read-in-place path so nothing is copied. A bare head behaves as today.
- `APICompare` / `Compare` in `repo_read_api_handler.go`; reuse ticket 05's head parsing and access check.
- `docs/api-reference.md`.

## Acceptance criteria

- [ ] A fork head returns the same commits and files as the page (handler test)
- [ ] Unreadable and missing heads are identical 404s; outside the network is 422
- [ ] A same-repository compare is byte-for-byte unchanged (existing tests pass)
- [ ] `repo:read` token scope is enough; docs updated
