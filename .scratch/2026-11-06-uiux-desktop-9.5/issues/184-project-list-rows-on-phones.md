# Delete project on every phone list row

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 41 and Claude shard 2 finding 3 (`projects` at 390).

## Problem

Each project row carries a full Delete project button, a permanent action, which at 390 takes most of the row and wraps the title.

## Scope

- Move Delete into a row overflow menu (or the project's settings) on every width

## Acceptance criteria

- [ ] Project rows show the title on one line at 390 and no inline destructive button
- [ ] Mock and real match in both themes
