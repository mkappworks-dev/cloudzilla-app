# Issue and pull request metadata fills the first phone screen

Created: 2026-12-19
Category: enhancement
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex findings 35, 44 and 45; Claude shards 1 (finding 4), 3 (finding 5), 4 (finding 8) and 6 (finding 8). States `new-issue`, `issue`, `issue-edit-open`, `pull`, `pull-new-compare-valid`, `w12-pull-new-metadata` at 820 and 390.

## Problem

#424 moved the sidebar above the composer and description below `lg`, as wave 11 asked, but five groups (assignees, labels, priority, milestone, reviewers) now come first even when empty, so on a new issue the Title field is a screen down and on a detail page the description is.

## Scope

- Below `lg`, form pages put Title (and branches on a new pull request) first, then a one-line metadata summary ("No assignees · No labels · …") that opens the full controls
- Detail pages show the title and description first and the same summary with set values, before the timeline
- Discussions follow the same order

## Acceptance criteria

- [ ] At 390 the Title field (new) or description (detail) is in the first screen in both themes
- [ ] Every metadata control stays reachable in one tap, and without JavaScript the summary is a `<details>`
- [ ] 1440 unchanged; mock and real match
