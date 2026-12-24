# 22. Issues: sub-issues and dependencies

| Field      | Value                                           |
| ---------- | ----------------------------------------------- |
| Status     | `ready-for-agent`                               |
| Blocked by | —                                               |
| Release    | v0.20.0                                         |
| Effort     | M–L                                             |
| Branch     | `feat/issue-hierarchy`                          |
| Worktree   | `.worktrees/feat+issue-hierarchy`               |
| PR title   | `feat(issues): sub-issues and blocked-by links` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Sub-issues with a progress count on the parent.
- Blocked by / blocks links between issues, shown on both and filterable in lists.

## Read first

- `docs/list-pattern.md`
- `docs/notifications.md`
- `GLOSSARY.md`

## Watch for

- Cross-repository links must hide an issue the viewer cannot read.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-issue-hierarchy/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
