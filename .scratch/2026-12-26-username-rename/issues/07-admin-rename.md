# 07: Rename from the admin pages

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 06

Spec: [../spec.md](../spec.md) (Requests; Pages)

## What to build

The admin routes, the actions on `/admin/users/{username}`, held names of deleted accounts on `/admin/users`, and mocks.

## Acceptance criteria

- [ ] A superadmin renames another account past the hold limit and releases a held name; their own account is refused
- [ ] A name held for a deleted account can be released
- [ ] Page and mock checked in light and dark at 1440, 820 and 390
