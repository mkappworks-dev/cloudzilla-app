# Profile, stars and activity on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 25–28; Claude shard 1 (findings 18 and 26), shard 4 (35) and shard 6 (31 and 32). States `profile`, `w11-profile-follow`, `w11-profile-followers`, `stars`, `activity`, `activity-pager`.

## Problem

Following shows no active tab. At 390 the contribution graph clips "Aug" with a faint fade, profile and activity tabs wrap to two lines ("All / activity"), and Unstar becomes a lone filled star that reads as "starred". The activity feed pages ten ungrouped events over 25 pages.

## Scope

- Following and Followers mark their place in the tab row
- Tabs stay on one line; Unstar keeps a word or accessible name with a distinct style
- The heatmap shows its month labels and a legend at 390
- Group repeated events in the feed (same actor, repository and action)

## Acceptance criteria

- [ ] Every profile view has a marked tab
- [ ] At 390 tabs and the Unstar control read correctly
- [ ] Mock and real match in both themes
