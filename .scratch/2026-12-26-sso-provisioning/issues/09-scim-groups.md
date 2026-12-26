# 09: SCIM groups

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03, 08

Spec: [../spec.md](../spec.md) (Groups)

## What to build

`/Groups` in full, and reconciling after each change.

## Files

`internal/service/scim_groups.go`

## Acceptance criteria

- [ ] Entra's and Okta's documented group requests work, both removal shapes included
- [ ] A renamed group keeps its mappings; a deleted one ends the memberships it gave
- [ ] An unmapped group changes nothing
- [ ] `excludedAttributes=members` leaves members out
- [ ] With `group_source` not `scim`, groups are stored and change no membership
