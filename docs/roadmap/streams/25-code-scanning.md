# 25. Security: code scanning

| Field      | Value                                                     |
| ---------- | --------------------------------------------------------- |
| Status     | `ready-for-agent`                                         |
| Blocked by | [02](./02-ci-job-model.md)                                |
| Release    | v0.17.0                                                   |
| Effort     | M                                                         |
| Branch     | `feat/code-scanning`                                      |
| Worktree   | `.worktrees/feat+code-scanning`                           |
| PR title   | `feat(security): code scanning alerts from SARIF uploads` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Upload SARIF from a CI Job or the API; show alerts per repository and on pull requests, with dismiss and reopen.

## Read first

- `docs/secret-scanning.md` (alert UI)
- `docs/ci.md`
- `docs/dependency-advisories.md`

## Watch for

- The upload token's scope comes from 02's `permissions`.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-code-scanning/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
