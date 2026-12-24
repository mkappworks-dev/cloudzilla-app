# 01: The Workflow token and a fork's path filter cover action files

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: stream 04 merged

Spec: [../spec.md](../spec.md) (Workflow token, Fork Runs)

## What to build

- A push, merge or API edit with the Workflow token is refused when it adds, changes or removes a file under
  `.cloudzilla/actions/`, or an `action.yml` or `action.yaml` in any directory. `.cloudzilla/workflows/` stays covered.
- The check compares trees and skips equal subtrees, so a large repository costs what its diff costs.
- `SameWorkflowsAsBranch` also compares `.cloudzilla/actions/`, scripts included.
- The refusal messages and `docs/access-control.md` name the new paths.

## Files

- `internal/service/workflow_token_service.go` and its callers
- `internal/service/code_service_workflows.go`, `workflow_run_paths.go`
- `docs/access-control.md`

## Acceptance criteria

- [ ] Push (update and new branch), merge and API edit are each refused for each guarded path, and allowed for
  `build.sh`
- [ ] Removing or renaming an action file is refused
- [ ] A person's push of the same change goes through
- [ ] A fork that changes only `.cloudzilla/actions/x/run.sh` gets no skipped-check success
