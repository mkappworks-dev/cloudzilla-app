# 02: Owner directory moves survive a crash

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Directory moves)

## What to build

A shared move for an owner directory with its journal row, used by `RenameOrg`, and the repair at startup.

## Acceptance criteria

- [x] A failed transaction leaves the directory at the old name and no journal row
- [x] A journal row with a moved directory is repaired at startup; one whose directory never moved is just removed
- [x] The repair waits for a rename running in another instance
- [x] A repository created under the old name meanwhile isn't lost by the repair
