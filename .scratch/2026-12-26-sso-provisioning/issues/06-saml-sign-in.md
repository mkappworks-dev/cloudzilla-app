# 06: SAML sign-in while SCIM is on

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (SAML sign-in while SCIM is on, Provisioned accounts)

## What to build

Refuse a NameID without an account while SCIM is on; the case-insensitive fallback; relinking when `nameid_field` changes; the corrected refusal text.

## Files

`internal/service/sso_provision.go`, `sso_saml.go`, `internal/handler/sso_handler.go`

## Acceptance criteria

- [ ] A provisioned person signs in, with `userName` and with `externalId` as the NameID
- [ ] Nobody is created while SCIM is on, and everything is as before while it is off
- [ ] A different case of the NameID signs in the same account; an account that isn't provisioned is matched exactly
- [ ] A provisioned account can't sign in with a passkey
- [ ] Changing the field relinks everyone or nobody
