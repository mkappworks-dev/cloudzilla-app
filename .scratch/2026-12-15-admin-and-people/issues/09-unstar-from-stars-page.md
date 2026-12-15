# 09: Unstar from the Stars page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 08

Spec: [../spec.md](../spec.md)

## What to build

- A labelled **Unstar** button (filled star icon) on each row of `/stars`, right-aligned in the row. It calls
  `DELETE /api/repos/{owner}/{repo}/star`; for a request from this page the response removes the row (and the count in
  the account subnav), and the last row removed shows "No starred repositories." A toast says "Unstarred owner/repo".
  The repository page's `StarButton` response is unchanged.
- This is the last ticket to land: delete `mockups/admin_and_people_options.html`, make sure no mock links to it, and
  fold nothing else (each ticket already updated its standing mock).
- Mocks: the Unstar button into `mockups/stars.html` (removing a row in its inline script).

## Acceptance criteria

- [ ] Unstar removes the row, updates the subnav count and keeps search, sort and page (handler test on the fragment)
- [ ] The repository page's star button still works
- [ ] Unstarring the last row on a page shows the right empty state
- [ ] `mockups/admin_and_people_options.html` is gone and nothing links to it
- [ ] `mockups/stars.html` and the real page checked at 1440, light and dark

