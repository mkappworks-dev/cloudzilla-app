# 41. Symbol search: find functions and types by part of their name

| Field      | Value                                                          |
| ---------- | -------------------------------------------------------------- |
| Status     | `ready-for-agent`                                              |
| Blocked by | [14](./14-code-navigation.md)                                  |
| Release    | v0.14.0                                                        |
| Effort     | M                                                              |
| Branch     | `feat/symbol-search`                                           |
| Worktree   | `.worktrees/feat+symbol-search`                                |
| PR title   | `feat(code): search functions and types by part of their name` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Find symbol suggests every definition in the repository whose name matches part of what was typed, at the commit being
  read.
- The field is also on the repository's front page and folder pages.
- Not the main search across repositories: that is [42](./42-main-symbol-search.md).

## Read first

- `docs/code-navigation.md`
- `docs/private-branches.md`

## Watch for

- Names on a branch the viewer can't see must not be shown, counted or suggested.
- Names come from untrusted files, and the typed text must never act as a pattern in the database.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-symbol-search/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
