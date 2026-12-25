# 01: Serve the API under /api/v1 and rewrite the old paths

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (One route table, What matches on a path, What keeps its path)

## What to build

- `middleware.APIAlias`, installed right after the access log.
- Every API route in `router.go` registered under `/api/v1`, except `/api/runner`.
- Every path rule in `internal/middleware/` matches the `/api/v1` form only.
- Signed requests verify against the path as sent.

## Files

- `internal/router/router.go`, `internal/middleware/{api_alias,scope,workflow_token,csrf,body_limit,api_rate_limit,repo_alias,auth}.go`

## Acceptance criteria

- [ ] Every route answers the same under both prefixes, for every kind of credential
- [ ] The runner's routes and `/v2` are where they were, and `/api/v1/runner/*` is `404`
- [ ] A signed request verifies on the path it was signed for, and on no other
- [ ] An encoded prefix reaches no route
- [ ] The access log shows the path as sent
