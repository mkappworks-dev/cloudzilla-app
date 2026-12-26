# 10: SAML groups

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 08

Spec: [../spec.md](../spec.md) (Groups)

## What to build

Read the groups attribute from the verified assertion and reconcile the person at sign-in.

## Files

`internal/service/sso_saml.go`, `sso_saml_groups.go`, `testdata/saml/`

## Acceptance criteria

- [ ] A captured Keycloak response with groups puts the person in the mapped team
- [ ] A missing or empty attribute removes synced memberships only
- [ ] Entra's `groups.link` changes nothing and logs a warning
- [ ] A first sign-in that creates the account gets its teams too
- [ ] A confirmation by SAML changes no membership
- [ ] A failing sync doesn't block the sign-in
