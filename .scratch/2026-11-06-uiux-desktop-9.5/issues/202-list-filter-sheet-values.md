# Phone Filters sheet hides values; counts ignore filters

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 48–50; Claude shard 4 (finding 15) and shard 7 (18, 19 and 21). States `w14-issues-filters-open`, `w14-my-pulls-filters-open`, `w14-issues-filtered-chips`, `account-issues-author-menu`, `w12-repo-pulls-markers` at 820.

## Problem

The Filters sheet from ticket 190 lists Author, Label and the rest as accordions without their current value, though the badge says one is set, and it covers the active chips. With `label:bug` and one result the tabs still say "Open 9 / Closed 9"; `sort:updated` shows as a filter chip while Sort shows nothing. At 820 Repository or Checks and Sort wrap alone onto a second row.

## Scope

- Each accordion row shows its value ("Author · @me")
- Chips stay visible above the open sheet
- State counts follow the filter or are labelled as totals; the sort shows on the Sort button, not as a filter chip
- At 820 the bar fits one row or switches to the Filters sheet

## Acceptance criteria

- [ ] An open sheet shows every active value
- [ ] Counts and sort read consistently
- [ ] Mock and real match in both themes
