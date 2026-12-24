# 11. AI assist: summaries, review and triage

| Field      | Value                                                                   |
| ---------- | ----------------------------------------------------------------------- |
| Status     | `needs-triage`                                                          |
| Blocked by | [10](./10-mcp-server.md)                                                |
| Release    | v0.15.0                                                                 |
| Effort     | L                                                                       |
| Branch     | `feat/ai-assist`                                                        |
| Worktree   | `.worktrees/feat+ai-assist`                                             |
| PR title   | `feat(ai): pull request summaries, review suggestions and issue triage` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Admin-configured model provider with the instance's own API key; off by default.
- Pull request summary, review suggestions as pending review comments, and suggested labels and duplicates for new
  issues.
- Per-repository opt-in; private repositories need an explicit admin setting.

## Read first

- `docs/configuration.md`
- `docs/pr-merge.md`
- `docs/notifications.md`

## Watch for

- Sending code to an outside provider is data egress: the admin must see what leaves the instance, and which
  repositories it comes from.
- Go through 10's tools so the assistant can never read what its user cannot.
- Needs a go/no-go on providers and pricing exposure before the spec.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-ai-assist/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
