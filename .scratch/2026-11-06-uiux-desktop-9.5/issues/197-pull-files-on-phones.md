# Pull request files on phones: gutters, first screen and thread width

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 18 and 19; Claude shard 2 (findings 13 and 14) and shard 3 (20). States `pull-files`, `w12-pull-files-wrap`, `pull-unresolved-link-viewport`, `pull-unresolved-threads-2`.

## Problem

At 390 two line-number gutters take about 100 of 340 px and the hunk header truncates; title, metadata, two tab rows, options and the outline fill the first screen. Inline threads stop at about 575 px in a 735 px diff at 1440, and at 390 the reply field is squeezed by Resolve conversation.

## Scope

- Below `sm`, one gutter (new line numbers) and a wrapping hunk header
- Inline threads span the diff width; Resolve sits on its own row at 390

## Acceptance criteria

- [ ] At 390 the first diff line shows on the first screen and the hunk header reads in full
- [ ] Threads span the diff at 1440
- [ ] Mock and real match in both themes
