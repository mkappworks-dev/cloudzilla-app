# Search members on the People tab

Created: 2026-12-18
Category: enhancement
Status: done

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

- [x] Store test: matches username and name substrings case-insensitively, filters by role, escapes `%` and `_`
- [x] `/{org}?tab=people&q=…&role=owner` renders only matching rows (router or handler test)
- [x] Works with JavaScript off (plain GET form)
- [x] Mock and real page match at 1440, 820 and 390 in light and dark

## Comments

**Claude, 2026-12-18.** The People tab's rows are now the shared `fragments.OrgMembers` row (role as text for now;
ticket 02 adds the controls), rendered into `#org-people-list` with the "N of M members" line and the empty state
inside it, so a later swap replaces them together. The disabled self-Remove is left out on the People tab: it crowded
the owner's own row at 390px. The Search button is the default size, not small, to match the field's height; the mock
follows.
