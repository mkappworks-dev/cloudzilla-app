# 07. CLI: cz parity

| Field      | Value                                                       |
| ---------- | ----------------------------------------------------------- |
| Status     | `done`                                                      |
| Blocked by | [01](./01-ci-triggers.md), [05](./05-api-versioning.md)     |
| Release    | v0.12.0                                                     |
| Effort     | M                                                           |
| Branch     | `feat/cz-parity`                                            |
| Worktree   | `.worktrees/feat+cz-parity`                                 |
| PR title   | `feat(cli): cz commands for runs, releases and pr checkout` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- `cz run list/view/rerun/cancel/watch`, and `cz workflow run` with dispatch inputs.
- `cz release list/create/upload/download`.
- `cz pr checkout`.

## Read first

- `docs/cli.md`
- `docs/ci.md`
- `docs/api-reference.md`

## Watch for

- New commands name the token scope they need, as the existing ones do.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-cz-parity/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
