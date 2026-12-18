# Search members on the People tab

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `OrgStore.SearchMembers(ctx, orgID, q, role)`: `ILIKE` on `users.username` and `users.name` (escape `%`, `_`, `\`),
  optional role, same order and columns as `ListMembers`. `OrgService.SearchMembers` validates `role` (empty, `owner`
  or `member`; anything else is ignored).
- `pageOrgProfile` reads `q` and `role` on `?tab=people` and lists the filtered members; `MemberCount` stays the
  unfiltered count.
- `orgPeopleList`: a GET form (`tab=people`, search input `q`, role `components.Select` with All roles, Owners,
  Members, and a Search submit that works without JavaScript; the select submits on change with JS); "N of M" when
  filtered; an empty state "No members match." with a Clear link.
- Mock: `mockups/org_profile.html` gains a `?tab=people` view with the search row.

## Acceptance criteria

- [ ] Store test: matches username and name substrings case-insensitively, filters by role, escapes `%` and `_`
- [ ] `/{org}?tab=people&q=…&role=owner` renders only matching rows (router or handler test)
- [ ] Works with JavaScript off (plain GET form)
- [ ] Mock and real page match at 1440, 820 and 390 in light and dark
