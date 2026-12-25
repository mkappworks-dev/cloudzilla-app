# 32. MCP server for agents

| Field      | Value                                                                     |
| ---------- | ------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                         |
| Blocked by | [05](./05-api-versioning.md), [13](./13-private-refs.md)                  |
| Release    | v0.20.0                                                                   |
| Effort     | M                                                                         |
| Branch     | `feat/mcp-server`                                                         |
| Worktree   | `.worktrees/feat+mcp-server`                                              |
| PR title   | `feat(mcp): an MCP server for repositories, issues, pull requests and CI` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- A Model Context Protocol endpoint on the instance: read and act on repositories, issues, pull requests, reviews and CI
  Runs and logs.
- Authenticated with existing access tokens and their scopes; each tool names the scope it needs.
- A docs page with setup for common MCP clients.

## Read first

- `docs/cli.md` (token scopes)
- `docs/api-reference.md`
- `docs/access-control.md`

## Watch for

- Reuse the services the JSON API calls; the MCP layer is a handler, never a second permission model.
- Tools read through 13's ref-level check, so a private branch never reaches an agent whose user cannot see it.
- Writes (comment, merge, re-run) need explicit scopes and the same audit log entries as the UI.
- Ship it labelled experimental: its tools may change shape without counting as a breaking change.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-mcp-server/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
