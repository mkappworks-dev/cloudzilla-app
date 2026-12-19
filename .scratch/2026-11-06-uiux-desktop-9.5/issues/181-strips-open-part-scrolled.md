# Strips still open part-scrolled

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 11; Claude shards 1 (finding 8), 5 (finding 8) and 6 (finding 1). States `my-pulls`, `my-issues`, `w12-my-pulls-markers`, `attention`, `search`, the repository and org tab bars at 820 and 390.

## Problem

Ticket 157 starts strips on a whole tab, but some still open part-way scrolled ("ssigned 2", "sitories", "s 8"), and on `w12-my-pulls-markers` at 390 the selected "Created by you" tab is off-screen. The fade does not show on every clipped edge.

## Scope

- Run the strip alignment for every strip on load (including the account scope tabs and the strips rendered by the search and notifications pages) and on resize
- Show the fade on any edge that hides tabs

## Acceptance criteria

- [ ] At 820 and 390 every strip shows its current tab and starts on a whole label, in both themes
- [ ] Mock and real match
