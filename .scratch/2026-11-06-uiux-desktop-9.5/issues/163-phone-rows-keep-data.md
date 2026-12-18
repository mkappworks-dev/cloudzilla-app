# Repository home and contributors drop data at 390

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex findings 23 and 27; Claude shards 1 (finding 3) and 4 (finding 8). States `repo`, `w11-nojs-header`, `contributors`, `contributors-zero-lines` at 390.

## Problem

At 390 the repository home clips the latest commit to the author ("ines-no…") and drops its subject, while tree already fits the subject on a second line. Contributors keeps only name and commit count although its introduction describes weekly activity.

## Scope

- Repository home uses the tree page's two-line latest-commit layout below `sm`
- Contributor rows keep added and deleted lines and the weekly sparkline on a second line below `sm`

## Acceptance criteria

- [ ] At 390 the latest commit subject and each contributor's line counts are visible in both themes
- [ ] Mock and real match
