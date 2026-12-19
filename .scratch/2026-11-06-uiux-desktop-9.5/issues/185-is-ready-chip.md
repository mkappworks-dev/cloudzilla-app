# `is:ready` reads as mergeable

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 35 and Claude shard 5 finding 1 (`w11-my-pulls-ready`, `w11-my-pulls-status-menu`).

## Problem

The Status menu explains that Ready for review is every open non-draft, but the applied chip and the results say only `is:ready`, so pull requests with changes requested or conflicts read as ready to merge.

## Scope

- The chip and the list heading say "Ready for review", and rows that are blocked keep their Conflicts or Changes requested marker visible in that filter

## Acceptance criteria

- [ ] The filter cannot be read as "ready to merge"
- [ ] Mock and real match in both themes
