# 10. Code: tag protection and push rules

| Field      | Value                                        |
| ---------- | -------------------------------------------- |
| Status     | `ready-for-agent`                            |
| Blocked by | —                                            |
| Release    | v0.13.0                                      |
| Effort     | M                                            |
| Branch     | `feat/repo-rules`                            |
| Worktree   | `.worktrees/feat+repo-rules`                 |
| PR title   | `feat(repos): tag protection and push rules` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Tag protection: who may create, move or delete matching tags.
- Push rules: largest file size, protected paths, commit message pattern, rejected on push with a clear message.

## Read first

- `docs/git-transport.md`
- `docs/pr-merge.md` (branch protection)
- `docs/git-lfs.md`

## Watch for

- Rules run in the receive-pack path over HTTP and SSH alike; web commits must hit the same checks.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-repo-rules/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
