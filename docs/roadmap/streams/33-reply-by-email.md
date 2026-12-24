# 33. Later: reply by email

| Field      | Value                                                  |
| ---------- | ------------------------------------------------------ |
| Status     | `needs-triage`                                         |
| Blocked by | —                                                      |
| Release    | Later                                                  |
| Effort     | L                                                      |
| Branch     | `feat/reply-by-email`                                  |
| Worktree   | `.worktrees/feat+reply-by-email`                       |
| PR title   | `feat(notifications): reply to notifications by email` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Replies to a notification email become comments.

## Read first

- `docs/notifications.md`
- `docs/configuration.md`

## Watch for

- Needs inbound mail (IMAP or a webhook from a mail provider) and spoofing defences.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-reply-by-email/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
