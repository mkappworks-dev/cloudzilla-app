# 30. Pages: static site hosting

| Field      | Value                                                           |
| ---------- | --------------------------------------------------------------- |
| Status     | `needs-triage`                                                  |
| Blocked by | —                                                               |
| Release    | v0.19.0                                                         |
| Effort     | L                                                               |
| Branch     | `feat/pages`                                                    |
| Worktree   | `.worktrees/feat+pages`                                         |
| PR title   | `feat(pages): static site hosting from a branch or CI artifact` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Static sites served from a branch or a CI artifact, on a separate origin.

## Read first

- `docs/deployment.md`
- `docs/ci.md`

## Watch for

- User content on the forge's own origin would expose sessions: needs its own domain.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-pages/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
