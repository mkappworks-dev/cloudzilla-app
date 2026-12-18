# Invite a member with a role from the People tab

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Blocked by: 02.

## Scope

- Move `orgInviteMemberDialog` from `pages/org_settings.templ` to a fragment taking the org name, confirm factors, the
  target list id and the People `hx-vals`; settings renders it as before.
- The People tab's "Invite people →" link becomes an Invite member button (owners only) that opens the dialog; the
  added member appears in the swapped People list.
- Mock: the dialog on the People tab.

## Acceptance criteria

- [ ] The settings invite still targets `#org-members-list` (existing tests pass)
- [ ] From the People tab, inviting `alice` as Owner asks for confirmation and swaps `#org-people-list`
- [ ] Non-owners see no Invite button
- [ ] Mock and real page match at 1440, 820 and 390 in light and dark
