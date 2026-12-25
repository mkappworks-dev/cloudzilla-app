# 03: The gate and the waiting state

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Protection, Waiting; decisions 1, 4, 5, 7)

## What to build

- In `release`, after `needs` and `if`: resolve the name, refuse forks and refs that are not allowed, then hold the Job
  while a decision or the timer is missing.
- The Run's `waiting` status for a held Job, told apart from a fork Run by `no_secrets` in one helper that every caller
  of `CIStatusWaiting` uses.
- Timer sweep every 15 seconds, the 30-day expiry, superseding, and `cancel-in-progress` for a Run at a gate.
- Record who started a Run: trigger, re-runs, and the chain behind a Workflow token's dispatch.
- Deleting an environment cancels its waiting and queued Jobs.

## Files

- `internal/service/workflow_run_gate.go`, `workflow_run_schedule.go`, `workflow_run_create.go`,
  `workflow_run_service.go`
- `internal/store/workflow_run_store.go`

## Acceptance criteria

- [ ] Each rule holds or refuses the Job alone and together, with its message on the Job and its commit status
- [ ] A tag named like an allowed branch is refused, and so is a pull request's Run under a branch rule
- [ ] A waiting Run frees its slot, and passing the gate resumes it
- [ ] The fork **Approve** route cannot pass a gate, and a fork Run never reaches one
- [ ] A rule tightened while a Job waits applies to it
- [ ] Two instances advance one expired timer once
