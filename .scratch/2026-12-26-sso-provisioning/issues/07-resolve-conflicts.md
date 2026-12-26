# 07: Link, approve, rename and unlink

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 05

Spec: [../spec.md](../spec.md) (Conflicts)

## What to build

The admin actions on conflicts, single and bulk, and Unlink. Service and routes; the page is ticket 11.

## Files

`internal/service/scim_conflicts.go`, `internal/handler/scim_admin_handler.go`, `internal/service/admin_user_service.go`

## Acceptance criteria

- [ ] After Link, the IdP's lookup finds the account and SAML signs it in
- [ ] Link removes the password and Google sign-in and ends sessions, but not for a superadmin
- [ ] Link with revoke deletes tokens, SSH keys and passkeys
- [ ] A conflict that changed since it was shown is refused
- [ ] A superadmin and an LDAP account are refused in a bulk link
- [ ] After Unlink, and after `DELETE` and an unsuspension, a password reset link works
- [ ] Everything is confirmed and audited
