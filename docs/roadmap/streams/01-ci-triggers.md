# 01. CI: when Runs start

| Field      | Value                                                            |
| ---------- | ---------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                |
| Blocked by | —                                                                |
| Release    | v0.11.0                                                          |
| Effort     | M                                                                |
| Branch     | `feat/ci-triggers`                                               |
| Worktree   | `.worktrees/feat+ci-triggers`                                    |
| PR title   | `feat(ci): schedule, workflow_dispatch inputs and paths filters` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- `on.schedule` (cron), run on the default branch's tip by a multi-instance-safe scheduler.
- `on.workflow_dispatch.inputs` (string, boolean, choice, number), the `inputs` context, the Run workflow form and the
  API body.
- `paths` and `paths-ignore` on `push` and `pull_request`.

## Read first

- `docs/ci.md`
- `docs/adr/0004-workflow-format-is-a-github-actions-subset.md`
- `docs/repo-mirrors.md` (scheduler pattern)

## Watch for

- The spec and its five tickets are at `.scratch/2026-12-24-ci-triggers/` on `feat/ci-triggers`.
- Shares `internal/ci/workflow/workflow.go` and `docs/ci.md` with 02: go first, or agree an order.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-ci-triggers/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
