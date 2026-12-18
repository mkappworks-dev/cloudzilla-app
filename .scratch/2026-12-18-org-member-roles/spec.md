# Organization member roles, member search and roles on invites

Created: 2026-12-18
Category: enhancement
Status: done

Parent: wave 11 re-score, feature gap 4 in [audit](../2026-11-06-uiux-desktop-9.5/audit.md#feature-gaps). Docs to read
first: [organizations](../../docs/organizations.md), [access-control](../../docs/access-control.md) (Organization Roles,
Confirming sensitive actions), [list-pattern](../../docs/list-pattern.md), [htmx-patterns](../../docs/htmx-patterns.md).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/org-member-roles` | this T3 worktree | `feat(orgs): member roles, member search and roles on invites` |

One PR, one commit per ticket.

## Problem Statement

- **The People tab is read-only.** `/{org}?tab=people` lists every member with a role badge, but an owner who wants to
  promote, demote or remove someone has to leave for `/orgs/{org}/settings#members`, and the "Invite people →" link
  does the same. The settings card already has a role select per row, the promote confirmation and an invite dialog
  with a role choice; the page everyone reaches first has none of them.
- **No member search on the People tab.** An org with 40 members is one long list. The settings card filters in the
  browser only, so a filtered view has no address and needs JavaScript.
- **The admin Invite user dialog has no role.** It makes a sign-up link for one address and nothing else; an admin who
  invites someone for a team's org has to wait for the account and then add it by hand.

## Solution

1. **Search** (ticket 01). The People tab gets a GET search form: `q` matches username or display name
   (case-insensitive substring), `role` is `owner`, `member` or empty. Filtering runs in SQL
   (`OrgStore.SearchMembers`). The tab heading keeps the unfiltered count; a filtered view shows "N of M" and an empty
   state with Clear. Everyone who can see the tab can search it.
2. **Roles on the People tab** (ticket 02). For an owner, each row other than their own gets the settings card's role
   select, promote confirmation and Remove. Other viewers see the role as text. The rows are the shared
   `fragments.OrgMembers` row; the People tab renders it into `#org-people-list` and its actions carry `view=people`
   with the current `q` and `role` filter, so the swapped list stays filtered. The page renders the Confirm it's you
   dialog for owners.
3. **Invite with a role on the People tab** (ticket 03). The "Invite people →" link becomes an Invite member button
   that opens the settings card's dialog (username plus Member or Owner), moved to a shared fragment.
4. **Organization role on admin invitations** (ticket 04). The Invite user dialog gets an optional Organization field
   and a Role (Member or Owner). Redeeming the link creates the account and the membership in one transaction.

## Decisions (settled by default on 2026-12-18; reopen any that is wrong)

- **Org roles stay `owner` and `member`.** The audit asks for roles shown and changeable, not new roles; GitHub-style
  billing or moderator roles would need a permission model this instance doesn't have.
- **No permission rule changes.** Changing a role, removing someone else and inviting stay owner-only in
  `OrgService`; making someone an owner still needs the owner's confirmation (`confirmOwnerGrant`); the last owner still
  can't be demoted or removed (`OrgStore.changeMember` under the org row lock). The People tab only adds controls that
  call the same endpoints.
- **Server-side search, `q` plus `role`.** Not a `listquery` qualifier: the People tab is not a triage list, has no
  paging, and a role menu is clearer than teaching `role:`. Plain GET, so it works without JavaScript and is shareable.
  The settings card keeps its client-side filter.
- **The role filter travels as `role` on GET but `filter_role` on row actions**, since the role-change POST already
  uses `role` for the new role. Row actions get `view`, `q` and `filter_role` as `hx-vals` rendered server-side.
- **Admin invite: an org role, not an instance role.** The instance has two roles, `superadmin` and `user`. A
  superadmin-by-link would hand admin rights to whoever holds an unemailed bearer link for seven days, and superadmins
  are made at `/admin/users` with a confirmation; so the invite offers no instance role. Org roles are where roles live
  on this instance, so the dialog offers an optional organization and a role in it.
- **Admin invite owner grant needs nothing extra.** Every invitation already needs the superadmin's confirmation, and a
  superadmin can already add an owner directly (`AdminAddOwner`).
- **An org deleted before redemption** sets the invitation's `org_id` to NULL (`ON DELETE SET NULL`), so the account
  is created without a membership. The CHECK keeps `org_role` set whenever `org_id` is.
- **Org invites stay by username.** Inviting an email address to an org would let owners mint sign-up links, which only
  superadmins can do today; out of scope.
- **Out of scope**: teams on the People tab, paging members, bulk role changes, an org filter on the admin
  invitations card (it shows the org and role as text).

## Comments

**Claude, 2026-12-18.** All four tickets are done. The final sweep compared every affected mock with the real page at 390,
820 and 1440 in light and dark (People as owner, as member, filtered, empty and with the invite dialog; the settings
Members card; the admin Invite user dialog's org error; the invitations card; the invite page). No page scrolls
sideways. The mock's member view now drops the owner badge, New repository and the Settings tab, as the app does.
