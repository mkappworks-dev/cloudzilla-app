# 02. CI: what a Job gets

| Field      | Value                                                                           |
| ---------- | ------------------------------------------------------------------------------- |
| Status     | `done`                                                                          |
| Blocked by | —                                                                               |
| Release    | v0.11.0                                                                         |
| Effort     | M–L                                                                             |
| Branch     | `feat/ci-job-model`                                                             |
| Worktree   | `.worktrees/feat+ci-job-model`                                                  |
| PR title   | `feat(ci): services, job outputs, defaults, permissions and a dependency cache` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- `services` (sidecar containers on the Job's network).
- Job `outputs` read through `needs.<id>.outputs.*`.
- `defaults` (`run.shell`, `run.working-directory`) and `permissions` for the Job's token.
- A dependency cache keyed by a hash of files, stored through the storage `Backend`.

## Read first

- `docs/ci.md`
- `docs/adr/0003-workflow-code-runs-only-on-runners-in-containers.md`
- `docs/storage.md`

## Watch for

- Shares the parser and `workflow_run_create.go` with 01.
- `permissions` decides what 04 and 25 can rely on, and 03 (`uses:`) arrives later with third-party actions: design the
  token's scope model for actions now, not there.
- The cache must not leak between a fork Run and its base repository.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-ci-job-model/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
