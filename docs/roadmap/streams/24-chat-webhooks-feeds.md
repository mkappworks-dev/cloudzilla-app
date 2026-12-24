# 24. Integrations: chat webhooks and feeds

| Field      | Value                                                                 |
| ---------- | --------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                     |
| Blocked by | —                                                                     |
| Release    | v0.16.0                                                               |
| Effort     | S–M                                                                   |
| Branch     | `feat/chat-webhooks-feeds`                                            |
| Worktree   | `.worktrees/feat+chat-webhooks-feeds`                                 |
| PR title   | `feat(webhooks): Slack, Discord and Mattermost formats and RSS feeds` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Webhook payload formats for Slack, Discord and Mattermost, chosen per webhook.
- Atom feeds for a repository's commits, releases and tags, and a user's public activity.

## Read first

- `docs/webhooks.md`
- `docs/notifications.md`

## Watch for

- Feeds for private repositories need a token in the URL or are not offered: decide in the spec.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-chat-webhooks-feeds/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
