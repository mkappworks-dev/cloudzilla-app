# 04: `/admin/organizations` and its mock

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (`/admin/organizations`, Size; Q3)

## What to build

- Store list with owners, members, repositories and size
- Page, Add owner, Delete
- Mock, `index.html`, `COVERAGE.md`

## Acceptance criteria

- [ ] Delete is disabled with its reason while live repositories remain
- [ ] The delete dialog counts the deleted repositories that go for good
- [ ] Organizations with no active owner can be found
- [ ] Add owner returns to the list
