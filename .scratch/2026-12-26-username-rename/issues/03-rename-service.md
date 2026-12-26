# 03: Rename an account

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (The rename)

## What to build

`UserService.Rename`, the store transaction, the stored copies, and the current name in session claims.

## Acceptance criteria

- [ ] Repositories, wikis and soft-deleted copies move, and restore still works
- [ ] Every stored copy changes except `audit_log`; a test fails when a new name column isn't covered
- [ ] The fourth held name is refused, unless `SkipHoldLimit`; renaming back works at the limit
- [ ] A session from before the rename acts under the new name
- [ ] A create that read the old name before the rename fails instead of storing it
