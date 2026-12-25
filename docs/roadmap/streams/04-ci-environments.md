# 04. CI: deployment environments

| Field      | Value                                                                   |
| ---------- | ----------------------------------------------------------------------- |
| Status     | `done`                                                                  |
| Blocked by | [02](./02-ci-job-model.md)                                              |
| Release    | v0.11.0                                                                 |
| Effort     | L                                                                       |
| Branch     | `feat/ci-environments`                                                  |
| Worktree   | `.worktrees/feat+ci-environments`                                       |
| PR title   | `feat(ci): deployment environments with protection rules and approvals` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- `environment:` on a Job; environments per repository with their own secrets.
- Protection: required reviewers, a wait timer, allowed branches.
- Deploy history per environment on the Actions tab; the `environment` input type for 01's dispatch inputs.

## Read first

- `docs/ci.md`
- `docs/access-control.md`
- `docs/notifications.md`

## Watch for

- Builds on 02's `permissions` and token scopes.
- Edits the runner and the job spec, as 03 does: merge before it.
- An approval waits like a fork Run's approval: reuse that state, don't add a second waiting mechanism.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-ci-environments/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
