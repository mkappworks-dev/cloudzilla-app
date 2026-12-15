# 01: Users page: contains-search and a two-factor filter

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

- `model.AdminUserFilter` gets `TwoFactor` (`""`, `on`, `off`). `store/admin_user_store.go` filters on `totp_enabled`; the
  `Query` match becomes contains on lower-cased username or email, with `%`, `_` and `\` still escaped (replace
  `likePrefix`; keep a one-line note that the leading wildcard means a scan, accepted for the table size).
- `pages/admin_users.templ`: relabel the box "Username or email contains", add a **Two-factor** select (All, On, Off)
  after Status. The sort, pager and Reset URLs (`admin_users_helpers.go`) carry `twofactor`. An unknown value is ignored,
  like Role and Status.
- `docs/access-control.md` (Managing accounts) and `docs/api-reference.md` if the list is documented there: contains,
  and the new filter.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: `mockups/admin_users.html` gets the new label and select, working in its inline filter script; both themes.

## Acceptance criteria

- [ ] "novak" finds `ines.novak@example.com` and `novak-ci`; a search for `_` or `%` matches only those characters
  (store test, extending the existing wildcard test)
- [ ] The two-factor filter returns only on, only off, or all, and combines with Role, Status and the search (store test)
- [ ] Sorting and paging keep every filter (helper test)
- [ ] `mockups/admin_users.html` and the real page checked at 1440, light and dark

