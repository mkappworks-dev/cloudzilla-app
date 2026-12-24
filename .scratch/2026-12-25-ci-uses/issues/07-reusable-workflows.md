# 07: Reusable Workflows: Jobs, inputs, outputs and statuses

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 06

Spec: [../spec.md](../spec.md) (Reusable Workflows)

## What to build

- Parse `on.workflow_call`, and a Job with `uses` and its keys.
- Expand called Jobs under a calling Job, with `needs`, `if`, `matrix`, `fail-fast`, re-run and cancel.
- Inputs worked out when the calling Job is released, and outputs passed up.
- Statuses `ci/<calling job> / <called job>`, for skipped and path-filtered Runs too.
- `uses` on a Job keeps failing the parse outside tests until 08 lands.

## Files

- `internal/ci/workflow/`: new `call.go`; `expand.go`, `outputs.go`, `inputs.go`
- `internal/service/workflow_run_create.go`, `workflow_run_schedule.go`
- `internal/store/workflow_run_store.go`, `internal/db/migrations/`

## Acceptance criteria

- [ ] A calling Job is never claimed, and its result follows its Jobs
- [ ] A called Job waits for the calling Job's `needs`, and a later Job reads its outputs
- [ ] A wrong input type, a missing required input and an unknown one each fail with a message
- [ ] A skipped calling Job posts `success` for each called Job, and a path-filtered Workflow does too
- [ ] A failed-only re-run runs the failed called Job and what needs it
- [ ] Job names stay unique across two calls of one Workflow
- [ ] 4 levels pass and 5 fail; 50 Jobs are counted after expansion
