# 02: Apply a change to a new branch

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (One operation, What the base was before the merge, Conflicts, The commit)

## What to build

- A `CodeService` method that applies `from` → `to` on a branch's tip and commits it to a new branch.
- Finding what the base was before a merge. Closing keywords in a quoted subject.

## Acceptance criteria

- [ ] Every merge method reverts to exactly the base's files before it, Stack members included
- [ ] A conflict names every path and writes no ref
- [ ] An empty result is refused
- [ ] An unverified commit's pick is unsigned
