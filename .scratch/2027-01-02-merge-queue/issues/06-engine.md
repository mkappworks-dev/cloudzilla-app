# 06: Joining, building, landing and leaving

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Joining to Stacks, One worker)

## What to build

The queue service and its worker: build, settle, land, remove, recover. Auto-merge joins once and turns itself off. Timeline events, notifications and webhook actions.

## Acceptance criteria

- [ ] The commit on the base branch is the one whose checks passed, for each method and for a Stack
- [ ] Every row of the table of endings has a test
- [ ] Two workers, and a stop before and after the branch moves, land each entry once
- [ ] A failure rebuilds only what was behind it, and the old Runs are cancelled
- [ ] The time limit names the check that never reported
