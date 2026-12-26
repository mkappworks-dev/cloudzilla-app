# 04: Update users

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Updates)

## What to build

`PUT` and `PATCH` on `/Users/{id}`: identity, username through `UserService.Rename`, email, display name, and the superadmin limits.

## Files

`internal/service/scim_patch.go`, `scim_users.go`

## Acceptance criteria

- [ ] Both PATCH shapes of Entra and both methods of Okta work
- [ ] A new `userName` moves the SAML link even when the rename is refused, for each reason a rename can be refused
- [ ] A username the person chose is kept, and their own edits survive a repeated `PUT`
- [ ] An account with a password keeps its email, and a conflict is listed
- [ ] A superadmin's identity, email, name and username don't change; the identity is `409` and listed
- [ ] `scim.user.identity` records old and new values
