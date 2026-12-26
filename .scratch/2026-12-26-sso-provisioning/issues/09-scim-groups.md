# 09: SCIM groups

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 03, 08

Spec: [../spec.md](../spec.md) (Groups)

## What to build

`/Groups` in full, and reconciling after each change.

## Files

`internal/service/scim_groups.go`

## Acceptance criteria

- [x] Entra's and Okta's documented group requests work, both removal shapes included
- [x] A renamed group keeps its mappings; a deleted one ends the memberships it gave
- [x] An unmapped group changes nothing
- [x] `excludedAttributes=members` leaves members out
- [x] With `group_source` not `scim`, groups are stored and change no membership
