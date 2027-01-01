# 04: Routes

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 02, 03

Spec: [../spec.md](../spec.md) (Rules, API, Trace on the original)

## What to build

- The three routes, every check, the clean-up, and one function for what follows a new pull request.
- The timeline event.

## Acceptance criteria

- [x] Each refusal leaves no branch and no pull request
- [x] `pulls:write` and the Workflow token are refused
- [x] `TestPrivateBranch_NoRouteLeaksIt` covers the routes
