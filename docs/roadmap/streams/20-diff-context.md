# 20. Code: expand diff context

| Field      | Value                                                                                        |
| ---------- | -------------------------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                                            |
| Blocked by | —                                                                                            |
| Release    | v0.19.0                                                                                      |
| Effort     | M                                                                                            |
| Branch     | `feat/diff-context`                                                                          |
| Worktree   | `.worktrees/feat+diff-context`                                                               |
| PR title   | `feat(diffs): expand context and the pull request diff controls on commit and compare diffs` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Expand hidden context lines in every diff.
- Give commit and compare diffs the pull request diff's controls: split/unified, whitespace, file tree, viewed files.

## Read first

- `docs/code-browser.md`
- `docs/pr-merge.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-diff-context/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
