# Invite a member with a role from the People tab

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md). Blocked by: 02.

## Scope

- Move `orgInviteMemberDialog` from `pages/org_settings.templ` to a fragment taking the org name, confirm factors, the
  target list id and the People `hx-vals`; settings renders it as before.
- The People tab's "Invite people →" link becomes an Invite member button (owners only) that opens the dialog; the
  added member appears in the swapped People list.
- Mock: the dialog on the People tab.

## Acceptance criteria

- [x] The settings invite still targets `#org-members-list` (existing tests pass)
- [x] From the People tab, inviting `alice` as Owner asks for confirmation and swaps `#org-people-list`
- [x] Non-owners see no Invite button
- [x] Mock and real page match at 1440, 820 and 390 in light and dark

## Comments

**Claude, 2026-12-18.** Two fixes found in the live check. A plain-string `onchange`/`onclick` in `templ.Attributes` is
dropped by templ, so the role filter's submit-on-change (ticket 01) and the Invite button did nothing; both use
`templ.JSUnsafeFuncCall` now, and a page test asserts the rendered handlers. The heading's count went stale after a
removal or invite, so the list's response sends `OrgPeopleTotal` out of band. The dialog's empty error slot made an
extra gap above Username (in settings too); it is `empty:hidden`. Live: removing `ines-novak` from `?tab=people&q=novak`
and inviting her back as Member swapped the filtered list and moved the count 13 → 12 → 13.
