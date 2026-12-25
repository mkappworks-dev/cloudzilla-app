# 04: GitHub and GitLab clients

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (Talking to the source, The token)

## What to build

- One small interface that yields the source's records in pages, with a GitHub and a GitLab implementation.
- The guarded HTTP client: origin-bound token, redirect rules, response caps.
- Rate-limit waits, retries, and the `waiting` and `paused` states.
- The source check: token, private or public, highest numbers, and the token's account.
- Fake servers for both providers, used by every later ticket.

## Files

- New `internal/service/import_github.go`, `import_gitlab.go`, `import_api.go`
- `internal/service/import_guard.go`

## Acceptance criteria

- [ ] A redirect or a next-page link to another origin never receives the token, subdomains included
- [ ] A redirect to a private address and one from `https` to `http` are refused
- [ ] `http://` with a token is refused unless local networks are allowed
- [ ] Each rate-limit header form waits for the right time and frees the slot
- [ ] A `401` pauses the job; a `500` is retried, then pauses it
- [ ] A response over 32 MiB stops early
- [ ] The `User-Agent` holds no instance, user or repository
