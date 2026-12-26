# 03: Create, read and list users

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Protocol, Provisioned accounts, Matching, Conflicts)

## What to build

`POST`, `GET` and list with filters on `/Users`; the username rule; adoption by NameID; `create` conflicts.

## Files

`internal/service/scim_users.go`, `scim_filter.go`, `internal/store/scim_store.go`, `testdata/scim/`

## Acceptance criteria

- [ ] Entra's and Okta's documented lookups and creates work, bodies copied verbatim
- [ ] An existing primary or additional email, a username, a held name and a reserved name each give `409` and one conflict row, however often retried
- [ ] No local account is linked, changed or revealed by a create or a lookup
- [ ] An account linked to the same NameID is adopted and keeps its username
- [ ] `password` is neither stored nor logged
- [ ] Two concurrent creates of one person make one account
