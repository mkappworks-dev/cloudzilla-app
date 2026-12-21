# Rename: show the old and the new path

Created: 2026-12-22
Category: enhancement
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 51; Claude shard 3 (39) and shard 8 (27). States
`w15-repo-rename`, `w15-repo-rename-dialog`, `w15-org-rename`.

## Problem

The field replaces the current name as you type and the repository dialog shows only the new one, so a near-identical
rename cannot be checked. The organization field has a "/" prefix and the repository field has none.

## Scope

- Both forms and the dialog show the current and the new full path
- One prefix pattern

## Acceptance criteria

- [ ] Before confirming, both paths are on screen
- [ ] Mock and real match in both themes
