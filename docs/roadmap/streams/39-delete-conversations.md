# 39. Delete issues, pull requests and discussions

| Field      | Value                                                                 |
| ---------- | --------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                     |
| Blocked by | 38                                                                    |
| Release    | v0.14.0                                                               |
| Effort     | L                                                                     |
| Branch     | `feat/delete-conversations`                                           |
| Worktree   | `.worktrees/feat+delete-conversations`                                |
| PR title   | `feat(access): delete issues, pull requests and discussions for good` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Administrators delete an issue, a pull request or a discussion for good, or several issues or pull requests at once.
- Authors can ask for their own to be deleted, where the repository allows it, and an administrator decides.
- The number is never used again, and the old address says that the item was deleted to people who could see it.

## Read first

- `docs/access-control.md`
- `docs/private-branches.md`
- `docs/stacked-prs.md`
- `docs/storage.md`
- `docs/webhooks.md`

## Watch for

- Copies of the text: the feed, notifications, webhook deliveries, CI logs, images and code navigation's stored names.
- A deleted private issue or hidden pull request must look the same as a number never used.
- `fix/activity-feed-leaks` changes how the feed is tied to issues and comments, and merges first.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-delete-conversations/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
