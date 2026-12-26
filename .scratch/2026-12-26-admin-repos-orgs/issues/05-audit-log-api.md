# 05: Audit log API and the `audit:read` scope

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: None

Spec: [../spec.md](../spec.md) (`GET /api/v1/admin/audit-log`; Q5, Q6, Q7)

## What to build

- The scope, who may create a token with it, and its expiry limit
- Store query by ID with the API's filters
- The route and its own superadmin check

## Acceptance criteria

- [x] A superadmin's session and an `audit:read` token can read it; every other token, and a demoted owner's, can't
- [x] `audit:read` opens nothing else but `GET /api/v1/user`
- [x] OAuth apps and device logins can't get the scope
- [x] Paging neither skips nor repeats while entries arrive
- [x] A bad filter is 400
- [x] A renamed account is found under both names
