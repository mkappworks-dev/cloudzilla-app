# 05: Environment secrets at the claim, and `url`

Created: 2026-12-25
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Secrets, Runner protocol)

## What to build

- `Values` takes the environment, with its precedence. The claim passes the Job's; a Job whose environment is gone is never claimed.
- Both server maskers add the environment's values.
- `url`: `JobSpec` and `FinishRequest` fields, resolved on the runner after the Steps, checked again on the server.
  `runnerapi.Protocol` becomes 2, needed only by a Job with `url`.

## Files

- `internal/service/ci_secret_service.go`, `ci_runner_service.go`, `workflow_log_service.go`,
  `workflow_token_service.go`
- `internal/ci/runnerapi/runnerapi.go`, `internal/ci/runner/job.go`

## Acceptance criteria

- [x] Every case under "Secrets" in the spec has a test, through the claim endpoint
- [x] An environment secret is masked in the log and in outputs by the server alone
- [x] `javascript:` and a `url` with a secret are dropped with a line in the log
- [x] A protocol 1 runner gets a Job with `environment` and not one with `url`, and the Run page says why
