# Organizations: Leave beside Settings; Add member without a team

Created: 2026-12-19
Category: enhancement
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 72 and 73; Claude shard 2 (finding 33) and shard 7 (23). States `organizations`, `org-people`, `w14-org-add-member-dialog`, `w14-org-settings-add-member`.

## Problem

A red Leave sits where a neighbouring row has Settings, at the same weight. Add member grants access at once but cannot place the member on a team, and the handle field has no lookup.

## Scope

- Leave moves into a row menu with a confirmation
- Add member offers an optional team and suggests handles as you type

## Acceptance criteria

- [ ] Leave is never in the Settings position
- [ ] Mock and real match in both themes
