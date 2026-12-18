# Change roles and remove members on the People tab

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md). Blocked by: 01.

## Scope

- `OrgMembersFragData` gains `ListID`, `Query` and `RoleFilter`; `fragments.OrgMembers` renders into that id
  (default `org-members-list`), targets it from every row action, and for the People view adds
  `hx-vals` `{"view":"people","q":…,"filter_role":…}` to the role select, promote form and Remove.
- Non-owners see the role as text and no Remove (the disabled self Remove stays for owners only).
- `AddOrgMember`, `RemoveOrgMember` and `UpdateOrgMemberRole` re-render the People list, filtered, when `view=people`;
  otherwise unchanged. Error responses keep their slots.
- The People tab renders `components.ConfirmIdentityDialog` for owners (`OrgData.Confirm`).
- Mock: owner and member views of the People tab rows.

## Acceptance criteria

- [x] Router tests: an owner changes a member's role from the People tab request shape and gets the filtered People
      list back; a member gets 422/403 and nothing changes; the last owner can't be demoted
- [x] Promoting still needs the owner's confirmation (existing test still passes; People request shape covered)
- [x] Owner sees role selects and Remove; a member sees role text only (page test)
- [x] Mock and real page match at 1440, 820 and 390 in light and dark

## Comments

**Claude, 2026-12-18.** Real usernames ("beatriz-fischer") were cut to a few letters at 390px beside the role select and
Remove, so a row now wraps its controls under the name when they don't fit (`flex-wrap`, the name block `basis-40`),
in the settings card too; a row with the role as text stays on one line. Live check on a seeded server: promoting
`ada-silva` from `?tab=people&q=silva` opened the promote dialog, then Confirm it's you; the swapped list kept the
search, and demoting needed no confirmation.
