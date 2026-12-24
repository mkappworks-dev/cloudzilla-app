# 08: `services` in the Workflow file

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 07

Spec: [../spec.md](../spec.md) (`services`)

## What to build

- Parse `services` with `image`, `env`, `credentials` and health `options`; at most 5; the messages for `ports`,
  `volumes` and other flags.
- Store on the Job (migration), send in `JobSpec`, and run through ticket 04's code: start before the checkout, wait
  before the first Step, add service logs when a Step fails.
- Resolve expressions in `env` and `credentials` on the runner.
- `docs/ci.md`: Services section, runner flags, Known limitations, troubleshooting.

## Files

- `internal/ci/workflow/`, `internal/db/migrations/`, `internal/model/`, `internal/store/workflow_run_store.go`
- `internal/service/workflow_run_create.go`, `ci_runner_service.go`, `internal/ci/runner/job.go`, `docs/ci.md`

## Acceptance criteria

- [ ] Parser tests for each key, each health flag, `--privileged`, `ports` and a bad name
- [ ] Stub-docker test of a whole Job with two services: order, network aliases, cleanup
- [ ] Empty credentials fail the Job and mention fork Runs
- [ ] Service output is masked
- [ ] Docs updated
