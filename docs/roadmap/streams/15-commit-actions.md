# 15. Code: cherry-pick and revert

| Field      | Value                                                                |
| ---------- | -------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                    |
| Blocked by | —                                                                    |
| Release    | v0.15.0                                                              |
| Effort     | M                                                                    |
| Branch     | `feat/commit-actions`                                                |
| Worktree   | `.worktrees/feat+commit-actions`                                     |
| PR title   | `feat(pulls): revert a merged pull request and cherry-pick a commit` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Revert a merged pull request or a commit into a new branch and pull request.
- Cherry-pick a commit onto another branch, as a new pull request.

## Read first

- `docs/pr-merge.md`
- `docs/stacked-prs.md` (restack engine)
- `docs/signed-commits.md`

## Watch for

- Reuse the merge engine's conflict detection; a conflict opens nothing and says which files.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-commit-actions/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
