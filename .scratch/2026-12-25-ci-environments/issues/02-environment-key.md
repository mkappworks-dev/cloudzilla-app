# 02: `environment` in the Workflow file

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (The `environment` key)

## What to build

- Parse the string and mapping forms, with the contexts each part takes, and each error with its line.
- Store the unresolved name and `url` on the Job; add the columns for the resolved environment and the gate.
- Remove `environment` from the rejected keys. This commit alone must not let a Job run ungated: until ticket 03, a Job
  with the key fails when it is released.

## Files

- `internal/ci/workflow/environment.go`, `workflow.go`, `internal/model/workflow_run.go`
- `internal/service/workflow_run_create.go`, `internal/store/workflow_run_store.go`

## Acceptance criteria

- [ ] Parser tests for both forms, matrix, inputs and `needs` outputs
- [ ] `secrets`, `env`, `steps` and `github.token` in `name` fail with the line
- [ ] A Job with the key never runs before the gate exists
