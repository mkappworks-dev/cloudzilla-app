# 05: Suspend, unsuspend and DELETE

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Suspension)

## What to build

`active` and `DELETE`, through `UserStore.Suspend`, with the `suspended_by_scim` mark.

## Files

`internal/service/scim_users.go`, `internal/store/admin_user_store.go`

## Acceptance criteria

- [x] A suspended account is refused over a session, a token, SSH and git over HTTP
- [x] `"False"`, `false` and a path-less replace all suspend; an unparseable value is `400`
- [x] A suspension by hand is not lifted; SCIM's own is
- [x] A request that suspends and is refused for another change still suspends
- [x] The last active superadmin is refused and audited, also when two are suspended at once
- [x] `DELETE` unlinks, keeps repositories and the username, and a new person with the same address can't sign in to the old account
