# 01: Token downloads and what a Run waits for

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: stream 05 merged

Spec: [../spec.md](../spec.md) (Server additions; decision 1)

## What to build

- Open `GET` and `HEAD /{owner}/{repo}/releases/download/{tag}/{name}` to the read scopes, inside a token's targets, and
  to a Workflow token with `contents: read`.
- `waiting_for` on the API's Run and `environment` on its Job.

## Files

- `internal/middleware/scope.go`, `internal/handler/actions_api_handler.go`
- `docs/api-reference.md`, `docs/access-control.md`

## Acceptance criteria

- [ ] A `repo:read` token downloads a file of a private repository, and a draft's only with write access
- [ ] A token limited to another repository, and a `packages:read` one, get `403`
- [ ] `POST`, the upload route and every other web route stay as they were
- [ ] `waiting_for` is right for a fork Run, a review and a timer, and absent on a Run that doesn't wait
