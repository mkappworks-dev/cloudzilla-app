# 06: Followers and following lists

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md)

## What to build

- `?tab=followers` and `?tab=following` on `/{user}`, paged like the other profile tabs (`profileTabPageSize`). Rows are
  an avatar, username, name or location line and the Follow button (not shown for yourself). Add the two tabs' empty
  states ("No followers yet", "Not following anyone").
- `buildFollowersTabData` / `buildFollowingTabData` in `user_page_handler.go`, calling `FollowService` only.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: both tabs into `mockups/profile.html` (`?tab=` states, as the stars tab does).

## Acceptance criteria

- [x] Each tab lists the right users in order and pages (handler test)
- [x] The row button follows and unfollows in place
- [x] Empty states render for a user with no followers and one following nobody
- [x] `mockups/profile.html` and the real page checked at 1440, light and dark

