# 02: SCIM settings, token, authentication and discovery

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Protocol, Credential)

## What to build

Migration 213 (`scim_tokens`, `scim_users`, `scim_conflicts`, `users.suspended_by_scim`, the `sso_configs` provider check). `SCIMService`, the SCIM auth middleware, error format, rate-limit resource and body limit, and the three discovery routes. Admin routes for the switch, the settings and the tokens.

## Files

`internal/service/scim_service.go`, `internal/store/scim_store.go`, `internal/middleware/scim.go`, `api_alias.go`, `internal/handler/scim_handler.go`, `internal/router/router.go`

## Acceptance criteria

- [ ] No session, personal, OAuth or Workflow token opens a SCIM route, and the SCIM token opens nothing else
- [ ] The token still works after its creator is suspended and after they are deleted
- [ ] An expired or deleted token is `401`; SCIM off is `403`; a third token is refused
- [ ] SCIM can't be turned on while SAML is off
- [ ] The address is not rewritten to `/api/v1`, and an address outside the IP allowlist is refused
- [ ] Creating and deleting a token are confirmed and audited
