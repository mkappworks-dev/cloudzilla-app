# 08: Group mapping and synced members

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Groups, Synced members)

## What to build

Migration 214 (`idp_groups`, `idp_group_members`, `group_mappings`, `synced` on `org_members` and `team_members`), the reconcile function, the mapping routes, and the guards on removing synced members.

## Files

`internal/service/group_sync.go`, `internal/store/group_sync_store.go`, `org_store.go`, `team_store.go`

## Acceptance criteria

- [ ] Sync never removes a member added by hand or an owner, nor changes a role
- [ ] A person keeps a team while any mapped group gives it
- [ ] A synced organization membership ends only when no group gives it and no team holds the person
- [ ] Every route that makes someone an owner clears `synced`
- [ ] Removing a synced member or leaving is `409` while sync is on and works while it is off
- [ ] Switching the source removes nobody; deleting a mapping, a team or an organization leaves nothing behind
- [ ] A sync racing a removal or a promotion leaves a consistent result
