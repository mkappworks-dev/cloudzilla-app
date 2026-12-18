# Organization and role on admin invitations

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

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

- [ ] Store test: redeeming an invitation with an org adds the membership with its role; one whose org was deleted
      creates the account alone
- [ ] Handler test: an unknown org re-renders the dialog with a field error; a valid one creates the invitation with
      the org and role
- [ ] Migration applies on a fresh DB and on one with existing invitations
- [ ] Mock and real dialog match at 1440, 820 and 390 in light and dark
