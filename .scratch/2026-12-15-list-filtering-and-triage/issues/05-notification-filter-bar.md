# Notification filter bar: search, reason and repository

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 04

Spec: [../spec.md](../spec.md).

## Scope

- `PageNotifications` keeps `?filter`, `?reason` and `?page` and adds `?repo` and `?q` (search text). The search form's
  `?f`/`?q` goes through `listquery` (`repo:`, `reason:`, `is:saved|unread|read`, free text) and redirects to that
  canonical address.
- Store filter gains `Repo` (`owner/name`) and `Text` (case-insensitive substring over subject title, repo name and
  actor name); the SQL stays fixed fragments with numbered parameters.
- Inbox renders `components.ListFilterBar` (placeholder `Search or filter, e.g. repo:acme-corp/api reason:mention
  is:saved`) with Reason and Repository menus; Repository lists the repositories the user has notifications from, with
  a note when capped. The reason chips are removed.
- Every inbox endpoint carries `q`; `all=1` resolves the whole filtered set. "Mark all as read" stays hidden under any
  filter (extends the existing rule for reasons).
- Empty state: "No notifications match these filters." plus Clear filters.
- Docs: `docs/notifications.md` pages table; `docs/list-pattern.md`.
- Standing mock: `notifications.html`, `COVERAGE.md`.

## Acceptance criteria

- [ ] `repo:`, `reason:`, `is:saved` and free text filter correctly, singly and together, in SQL
- [ ] Select-all-across-pages under a filter acts on exactly the filtered set
- [ ] Works without JavaScript for the filter; back/forward and shared URLs reproduce the view
- [ ] Row and bulk actions keep the filter after the swap
- [ ] Standing mock updated; verified at 1440 in light and dark
