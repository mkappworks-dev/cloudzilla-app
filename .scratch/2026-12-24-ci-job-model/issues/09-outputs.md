# 09: Step `id` and Job `outputs`

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 05, 07

Spec: [../spec.md](../spec.md) (Job `outputs`)

## What to build

- Parse Step `id` and Job `outputs`; the `steps` and `needs.<id>.outputs` contexts, with unknown references as parse
  errors.
- `GITHUB_OUTPUT` per Step; outputs evaluated at the end and sent in `FinishRequest`; stored on the Job (migration).
- `needs` outputs for the server's `if:` and in `JobSpec`, with the matrix rule and the re-run rule.
- Drop outputs that contain a masked value, on the runner and on the server.
- `docs/ci.md`: Outputs section, contexts, limits, the injection advice.

## Files

- `internal/ci/workflow/`, `internal/ci/runnerapi/runnerapi.go`, `internal/ci/runner/job.go`
- `internal/service/workflow_run_schedule.go`, `ci_runner_service.go`, `internal/store/workflow_run_store.go`, `docs/ci.md`

## Acceptance criteria

- [ ] A value goes from a Step through `needs` into another Job's `env` and `if:`
- [ ] Unknown Step, Job and output names fail the parse with the line
- [ ] Matrix: the last to finish wins, and an empty value does not replace a set one
- [ ] A failed-only re-run reads the earlier attempt's outputs
- [ ] An output with a secret or the token is dropped by the runner, and by the server when the runner does not
- [ ] Over 1 MiB fails the Job with a message
- [ ] Docs updated
