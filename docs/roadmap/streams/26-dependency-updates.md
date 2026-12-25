# 26. Security: dependency update pull requests

| Field      | Value                                             |
| ---------- | ------------------------------------------------- |
| Status     | `ready-for-agent`                                 |
| Blocked by | [01](./01-ci-triggers.md)                         |
| Release    | v0.17.0                                           |
| Effort     | L                                                 |
| Branch     | `feat/dependency-updates`                         |
| Worktree   | `.worktrees/feat+dependency-updates`              |
| PR title   | `feat(security): dependency update pull requests` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Scheduled checks for newer versions of the dependencies already parsed for advisories; open one pull request per
  update, grouped by a config file.

## Read first

- `docs/dependency-advisories.md`
- `docs/ci.md`
- `docs/pr-merge.md`

## Watch for

- Runs from 01's scheduler.
- Pull requests are opened by a bot account: decide whose permissions it has.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-dependency-updates/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
