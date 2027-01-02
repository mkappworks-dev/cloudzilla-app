# 08: API and `cz`

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 07

Spec: [../spec.md](../spec.md) (API and `cz`)

## What to build

The three routes, their scopes, the refusal of `state=merged`, and `cz pr merge`.

## Acceptance criteria

- [ ] `pulls:write` alone can't add or remove
- [ ] A Workflow token can't add
- [ ] `cz pr merge` says that it queued
- [ ] The new routes are in `TestPrivateBranch_NoRouteLeaksIt`
