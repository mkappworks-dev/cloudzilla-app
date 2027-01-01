# 02: Move the merge out of the handlers

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: None; start after stream 19 has merged

Spec: [../spec.md](../spec.md) (One worker)

## What to build

`mergePull`, `mergeStack`, `finishMerge`, `tryAutoMerge` and `autoMergeAfter` move to a merge service. Handlers map its refusals to a status. Behaviour doesn't change, apart from the wake-up below.

- A Run that finishes wakes auto-merge, as a status posted through the API does.

## Acceptance criteria

- [ ] Existing merge, Stack and auto-merge tests pass unchanged in meaning
- [ ] A test arms auto-merge, finishes a Run on a runner and sees the merge; it fails without the change
