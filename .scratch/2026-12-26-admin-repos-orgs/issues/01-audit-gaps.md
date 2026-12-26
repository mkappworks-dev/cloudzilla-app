# 01: Audit entries for the actions that write none

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Audit entries; Q4)

## What to build

- `repo.archive`, `repo.unarchive`, `repo.delete`, `repo.restore` and `org.transfer`, written by the existing handlers

## Acceptance criteria

- [ ] Each action writes one entry with the actor, the target and its metadata, for an owner as for an admin
- [ ] A refused action writes none
- [ ] Every new constant has a label
