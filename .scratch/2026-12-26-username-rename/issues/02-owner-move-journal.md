# 02: Owner directory moves survive a crash

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (Directory moves)

## What to build

A shared move for an owner directory with its journal row, used by `RenameOrg`, and the repair at startup.

## Acceptance criteria

- [ ] A failed transaction leaves the directory at the old name and no journal row
- [ ] A journal row with a moved directory is repaired at startup; one whose directory never moved is just removed
- [ ] The repair waits for a rename running in another instance
- [ ] A repository created under the old name meanwhile isn't lost by the repair
