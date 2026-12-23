# Attention and Activity are grouped by time

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: none

Spec: [../spec.md](../spec.md).

## What to build

Attention splits at three days; Activity groups by day.

## Acceptance criteria

- [ ] "Waiting 3 days or more" and "Newer" with counts when sorted by longest waiting; one plain list for the other sorts
- [ ] Type badge, author and waiting time on each item
- [ ] Activity groups: Today, Yesterday, Earlier this week, then Older
- [ ] Merged and closed events record and show the title
- [ ] A profile's activity list is unchanged
- [ ] Matches its mock in light and dark at 1440, 820 and 390
