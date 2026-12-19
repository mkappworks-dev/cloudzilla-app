# Copied replaces the commit hash

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 38; Claude shard 4 (finding 28). States `repo-commits-copied-viewport`.

## Problem

After copying, "Copied" takes the place of the short hash, so the user cannot check what was copied and the column shifts.

## Scope

- Keep the hash and show the confirmation on the copy icon or beside it

## Acceptance criteria

- [ ] The hash stays visible after copying and the row does not shift
- [ ] Mock and real match in both themes
