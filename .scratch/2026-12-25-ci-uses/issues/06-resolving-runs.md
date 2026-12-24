# 06: Actions end to end: resolve, store, fetch and check again

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 03, 04, 05

Spec: [../spec.md](../spec.md) (Resolving a Run, Fork Runs)

## What to build

- `workflow_run_sources`, written with the Run and read by re-runs.
- Run creation with the resolver: at once for sources that are here, in the background for a fetch, with the sweep for a
  Run that never finished it.
- Re-run of a Run whose sources could not be resolved.
- The access check on re-run, approval, claim and download.
- Fork Runs that need a fetch wait with no Jobs, and resolve after approval.
- `uses` on a Step stops failing the parse.

## Files

- `internal/service/workflow_run_create.go`, `workflow_run_service.go`, `ci_runner_service.go`
- `internal/store/workflow_run_store.go`, `internal/db/migrations/`

## Acceptance criteria

- [ ] A push with a local, a same-owner and an outside action runs all three
- [ ] A re-run after the tag moved runs the first commit
- [ ] Withdrawing access between creation and claim, claim and download, and before a re-run ends the Job or refuses the
  re-run with a message
- [ ] A slow host delays neither the push nor another Run of the repository
- [ ] A fork Run makes no request before approval, and one that leaves both directories unchanged may
- [ ] A failed fetch leaves a failing `ci/<workflow file>` status, and Re-run tries again
- [ ] A server stopped during a fetch leaves no Run open for good
