# 21. Code: maintainers push to fork pull requests

| Field      | Value                                                               |
| ---------- | ------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                   |
| Blocked by | —                                                                   |
| Release    | v0.19.0                                                             |
| Effort     | L                                                                   |
| Branch     | `feat/fork-maintainer-push`                                         |
| Worktree   | `.worktrees/feat+fork-maintainer-push`                              |
| PR title   | `feat(pulls): let maintainers push to a fork pull request's branch` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- An "Allow edits by maintainers" switch on a cross-repository pull request; when on, base-repository writers can push
  to the head branch over HTTP, SSH and web edits.

## Read first

- `docs/git-transport.md`
- `docs/access-control.md`
- `docs/stacked-prs.md`

## Watch for

- The permission is per pull request and per branch, not a write grant on the fork: check it in the receive-pack path.
- Closing or merging the pull request ends the grant.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-fork-maintainer-push/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
