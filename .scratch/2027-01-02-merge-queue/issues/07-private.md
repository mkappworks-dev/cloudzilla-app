# 07: Private entries

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 06

Spec: [../spec.md](../spec.md) (Private branches)

## What to build

Waiting behind entries that readers can't see, the publish answer, and Make private on a queued branch.

## Acceptance criteria

- [ ] No Run, log or queue commit shows a hidden entry's commits to others
- [ ] A changed audience removes the entry
- [ ] The new routes are in `TestPrivateBranch_NoRouteLeaksIt`
