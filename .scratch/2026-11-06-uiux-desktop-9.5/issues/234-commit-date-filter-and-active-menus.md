# Commit filters: UTC dates over local times, menus not marked active

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 10; Claude shard 6 (6 and 7). States
`w11-commits-filter-open`, `w11-commits-filtered`, `w11-commits-merges-only`.

## Problem

The Date menu filters "Author dates, in UTC" while rows show local time (GMT+1), so a commit near midnight looks out of
range. Author, Date and Merges do not show when they are active.

## Scope

- Say how the filter relates to the times shown, or filter in the viewer's zone
- Active menus carry the count that board and issue filters use

## Acceptance criteria

- [x] A filtered list shows dates that agree with the range as described
- [x] Each active menu is marked
- [x] Mock and real match in both themes

## Comments

The rows were the odd one out: the filter and the day headings already used UTC days, so the row times now stay in UTC
too, as in the audit log. Filtering in the viewer's zone would make a shared address give different results per reader.
