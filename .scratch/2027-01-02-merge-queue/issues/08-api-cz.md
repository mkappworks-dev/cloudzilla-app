# 08: API and `cz`

Created: 2027-01-02
Category: enhancement
Status: done
Blocked by: 07

Spec: [../spec.md](../spec.md) (API and `cz`)

## What to build

The three routes, their scopes, the refusal of `state=merged`, and `cz pr merge`.

## Acceptance criteria

- [x] `pulls:write` alone can't add or remove
- [x] A Workflow token can't add
- [x] `cz pr merge` says that it queued
- [x] The new routes are in `TestPrivateBranch_NoRouteLeaksIt`
