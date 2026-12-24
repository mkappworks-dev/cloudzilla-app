# 31. Code: web IDE

| Field      | Value                                             |
| ---------- | ------------------------------------------------- |
| Status     | `needs-triage`                                    |
| Blocked by | [14](./14-code-navigation.md)                     |
| Release    | v0.19.0                                           |
| Effort     | L                                                 |
| Branch     | `feat/web-ide`                                    |
| Worktree   | `.worktrees/feat+web-ide`                         |
| PR title   | `feat(code): a web editor for multi-file changes` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Edit several files and commit them together in the browser.

## Read first

- `docs/code-browser.md`

## Watch for

- 14's navigation is the first half of it: build on its index and views.
- A web editor is a write path: private branches (13) and push rules (10) apply to it.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-web-ide/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
