# 03: `/admin/repositories` and its mock

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Access, `/admin/repositories`, Size; Q1, Q8)

## What to build

- Store list with filters, sort and count; LFS totals for a page of repositories
- Page, actions, `repo_id` on restore, return to the list
- Mock, `index.html`, `COVERAGE.md`

## Acceptance criteria

- [ ] Search, state, visibility, sort and paging work together and survive an action
- [ ] A private repository's description is not on the page
- [ ] Outside admin mode the actions that need it are replaced by a link that comes back to the same list
- [ ] The chosen one of two deleted repositories with one name is restored
- [ ] A return address outside `/admin/` is ignored
