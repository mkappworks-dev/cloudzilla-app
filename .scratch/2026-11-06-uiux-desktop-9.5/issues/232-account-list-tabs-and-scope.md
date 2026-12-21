# Account pull requests: no tab selected, three tab rows on phones

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 19 and 53; Claude shard 4 (16) and shard 5 (2
and 38). States `w11-my-pulls-ready`, `w11-my-pulls-ci-failing`, `my-pulls`, `my-pulls-tab-count`,
`account-issues-author-menu`.

## Problem

With Ready for review on, neither a scope tab nor Open is selected and Open and Closed lose their counts. At 390 the
account tabs, the scope tabs and Open/Closed stack three deep, two of them scrolling on their own. Carried from wave 14,
now named by both.

## Scope

- Ready and draft keep Open selected, and both state tabs keep their counts
- A visible "All" scope when no scope applies
- Below `sm` the scope becomes a labelled picker

## Acceptance criteria

- [x] Every filtered view shows a selected scope and state
- [x] At 390 there are at most two tab rows
- [x] Mock and real match in both themes

## Comments

"All" is a permanent scope, not one that appears only when nothing else applies. A merged list gets a Merged tab, since
neither Open nor Closed counts it. The scope tabs and the state tabs are separate strips now: at 820 one strip pushed the
selected state off-screen.
