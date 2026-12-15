# 03: Create a user from the Users page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md)

## What to build

- `UserService.CreateByAdmin(ctx, username, email, name)`: validates the username (`ValidateOwnerName`) and the address,
  stores a bcrypt hash of 32 random bytes nobody sees (not an empty hash: an empty one means SSO and `IssueLink` refuses
  it), sets `is_invited = TRUE` so `allow_login = false` does not lock the account out, and sends the verification mail
  when SMTP is on (as `CreateFromInvitation` does). A username or email already taken is a typed error.
- `POST /api/admin/users` (superadmin, identity-confirmed): creates the account, then
  `PasswordResetService.IssueLink(…, PasswordResetByAdmin)` and returns a fragment with the link, shown once, with Copy
  and a note that it works once and lasts 24 hours. Audit action `admin.user.create` (`model/audit_log.go`, shown in the
  audit log page, docs table).
- `pages/admin_users.templ`: **New user** (default button) beside Invite user, with the dialog drawn in `mockups/admin_users.html`
  (username, email, optional name).
- Docs: `docs/access-control.md` (Managing accounts, audit actions, route table) and `docs/api-reference.md`.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: new user dialog and result into `mockups/admin_users.html`.

## Acceptance criteria

- [ ] The created user cannot sign in with any password, and the issued link sets one that then works (service test)
- [ ] An admin-created user signs in while `allow_login` is off
- [ ] A taken username or email shows an inline error and creates nothing (handler test)
- [ ] `admin.user.create` appears in the audit log with the new user as target
- [ ] The link is not stored in clear and is not shown again after the dialog closes
- [ ] Non-superadmins get 403; the identity confirmation is required
- [ ] `mockups/admin_users.html` and the real page checked at 1440, light and dark

