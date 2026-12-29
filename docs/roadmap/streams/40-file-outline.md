# 40. File outline

| Field      | Value                                                        |
| ---------- | ------------------------------------------------------------ |
| Status     | `done`                                                       |
| Blocked by | 14                                                           |
| Release    | v0.14.0                                                      |
| Effort     | M                                                            |
| Branch     | `feat/file-outline`                                          |
| Worktree   | `.worktrees/feat+file-outline`                               |
| PR title   | `feat(code): outline of the open file's functions and types` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- A list of what the open file defines beside the code, or of a Markdown file's headings. A click goes there.
- The file page can use the whole window's width.
- The file header's buttons in groups, and clearer expand and collapse icons in the Files panel.

## Read first

- `docs/code-navigation.md`
- `docs/code-browser.md`
- `docs/private-branches.md`
- `docs/htmx-patterns.md`

## Watch for

- Opening a file must not get slower, so the page itself parses nothing.
- Outlines share the server's two parses with lookups and reads, and must not hold those up.
- The route takes a `RefView`, and a hidden commit answers like a missing one.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-file-outline/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
