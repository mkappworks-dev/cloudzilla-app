# workflow_dispatch inputs: parsing, validation and the inputs context

Created: 2026-12-24
Category: enhancement
Status: done

Spec: [CI triggers](../spec.md).

## Scope

- Parse `on.workflow_dispatch.inputs`: `type` (`string`, `boolean`, `choice`, `number`; `environment` rejected),
  `description`, `required`, `default`, `options`. At most 25 inputs; GitHub's name rule.
- `WorkflowRunService.Dispatch` takes `inputs`, validates them against the Workflow at the dispatched commit and fills
  defaults; `DispatchInputsError` carries one message per input.
- Migration `184_workflow_run_inputs.sql` (re-check the number after merging `main`): nullable `workflow_runs.inputs`
  jsonb. A re-run reuses it.
- An `inputs` expression context on the server and in the `runnerapi` job spec. Booleans and numbers keep their type,
  so `if: inputs.dry_run` is false when unchecked. `github.event.inputs` fails the parse.
- `POST /api/repos/{owner}/{repo}/actions/dispatch` takes `inputs`; a validation error answers `422` with the messages.
- `docs/ci.md` (Inputs section, the `env:` pattern against script injection) and `docs/api-reference.md`.

## Files

- `internal/ci/workflow/workflow.go`, `expr.go`, tests
- `internal/service/workflow_run_create.go`, `workflow_run_schedule.go` (contexts)
- `internal/ci/runnerapi`, `internal/ci/runner/job.go`
- `internal/handler/actions_api_handler.go`, `internal/db/migrations/`

## Acceptance criteria

- [x] Parser tests for every type, option and error
- [x] Service tests for unknown, missing required, bad choice and bad number, and for defaults
- [x] API test for the `422` body; a re-run keeps the inputs
- [x] A runner test: a boolean input is a boolean in `if:` and a string in `${{ }}`
- [x] Docs updated
