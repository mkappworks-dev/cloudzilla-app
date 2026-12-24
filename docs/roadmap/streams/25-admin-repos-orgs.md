# 25. Admin: repository and organisation pages, audit log API

| Field      | Value                                                                       |
| ---------- | --------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                           |
| Blocked by | —                                                                           |
| Release    | v0.21.0                                                                     |
| Effort     | M                                                                           |
| Branch     | `feat/admin-repos-orgs`                                                     |
| Worktree   | `.worktrees/feat+admin-repos-orgs`                                          |
| PR title   | `feat(admin): repository and organization admin pages and an audit log API` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Admin pages listing every repository and organisation with size, owner and state, and their actions (transfer,
  archive, delete, restore).
- A read API for the audit log, filtered by actor, action and time.

## Read first

- `docs/access-control.md`
- `docs/organizations.md`
- `docs/api-reference.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-admin-repos-orgs/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
