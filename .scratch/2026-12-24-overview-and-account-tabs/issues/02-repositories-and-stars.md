# Repositories and Stars line up in columns

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: none

Spec: [../spec.md](../spec.md).

## What to build

Both tabs share one row with Language, Stars and Updated columns; Repositories adds Open PRs.

## Acceptance criteria

- [x] Column header on desktop, stacked facts below `lg`
- [x] Private, Fork, Template and Archived badges; no Public badge
- [x] Transfers waiting is a button beside New repository, absent when there are none
- [x] Stars uses the same filter bar, and a star icon button removes a star
- [x] The commit count, and the git walk behind it, is gone from Repositories
- [x] Matches its mock in light and dark at 1440, 820 and 390
