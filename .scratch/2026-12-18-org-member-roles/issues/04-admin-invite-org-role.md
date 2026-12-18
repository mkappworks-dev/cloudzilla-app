# Organization and role on admin invitations

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- Migration 175: `invitations.org_id BIGINT REFERENCES organizations(id) ON DELETE SET NULL`, `org_role TEXT` with
  `CHECK (org_role IN ('owner','member'))` and `CHECK (org_id IS NULL OR org_role IS NOT NULL)`.
- `model.Invitation` gains `OrgID *int64`, `OrgRole` and `OrgName` (read through a join for lists).
- `InvitationService.Create` takes an optional org name and role: unknown org → `ErrOrgNotFound`; a role other than
  `owner`/`member` → `ErrInvalidOrgRole`; role defaults to `member` when an org is given.
- `UserStore.CreateFromInvitation` adds the membership in the same transaction as the claim and the insert, when the
  invitation still names an org.
- `CreateInvitation` reads `org` and `org_role`; the Invite user dialog on `/admin/users` gets an Organization field
  (optional) and a Role select; the invitations card on `/admin/settings` shows "joins acme as Owner".
- The `/invite/{token}` page says which organization the account will join.
- Mock: `mockups/admin_users.html` dialog.

## Acceptance criteria

- [x] Store test: redeeming an invitation with an org adds the membership with its role; one whose org was deleted
      creates the account alone
- [x] Handler test: an unknown org re-renders the dialog with a field error; a valid one creates the invitation with
      the org and role
- [x] Migration applies on a fresh DB and on one with existing invitations
- [x] Mock and real dialog match at 1440, 820 and 390 in light and dark

## Comments

**Claude, 2026-12-18.** `InvitationService.CreateWithOrg` takes the org by name (`Create` calls it with none); the
service gets the org store through `WithOrgs`. `UserStore.insertClaimed` takes an `after` step that runs once the user
has its ID, so the membership joins the claim and the insert in one transaction. An org delete racing a sign-up can
deadlock with it; Postgres aborts one and the link stays unclaimed. The migration was applied to a fresh DB and
re-applied to a seeded one holding an invitation (left without an org). Live: an unknown org kept the dialog's values
with the field's error; `neo@example.test` invited to `northwind-dev` as Owner saw "Your account joins northwind-dev as
Owner." and signed up as an owner. The mock gains `?dialog=invite&state=orgerror`, the invitations card's org line, the
invite page's note, and the card's Delete now matches the real outlined button. The API reference also documents the
People tab's `view=people` parameters (tickets 02 and 03).
