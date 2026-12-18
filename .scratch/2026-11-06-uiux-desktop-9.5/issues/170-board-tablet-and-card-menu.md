# Board: third column clipped at 820, card menu under the next card

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex findings 56 and 57; Claude shards 4 (finding 7) and 6 (finding 8). States `project-board`, `project-detail-board`, `project-card-move-menu`.

## Problem

At 820 the board shows two columns and clips Done with no scroll cue. The card Move menu opens under the next card, whose drag handle and ellipsis show through, and in dark it blends into the card.

## Scope

- From `sm` to `lg` the board scrolls with an edge fade (or uses the phone stage picker)
- The card menu renders above neighbouring cards with the menu surface and border

## Acceptance criteria

- [ ] At 820 every column is reachable and the overflow is visible
- [ ] The Move menu is unobstructed in both themes; mock and real match
