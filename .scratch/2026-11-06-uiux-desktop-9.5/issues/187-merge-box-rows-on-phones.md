# Merge box rows squeeze on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 36 and Claude shard 6 finding 4 (`pull`, `pull-behind`, `pull-unresolved-threads-2` at 390).

## Problem

At 390 "3 commits ahead, 1 behind the base branch · not required to merge" wraps to six lines beside Update branch, and the divergence repeats in the heading and the row.

## Scope

- Below `sm` merge box rows put their action under the text
- State the divergence once

## Acceptance criteria

- [ ] At 390 no merge box row wraps beyond two lines beside a button, in both themes
- [ ] Mock and real match
