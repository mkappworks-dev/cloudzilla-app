# 04: Fetch, store and expire outside sources

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Outside sources)

## What to build

- `ci.allowed_action_sources`, `ci.max_action_bytes` and `ci.action_retention`, with the list checked at startup.
- A fetch over the import client with a guard that is always on and refuses redirects, inside the size, time and
  concurrency limits.
- Reachability: tip at depth 1, else branches and tags with history.
- A tar.gz written from the git tree, with hostile names refused.
- `ci_action_sources` and its objects, reused by later Runs, and expired by the hourly CI sweep.
- `docs/configuration.md` and `docs/storage.md`.

## Files

- `internal/service/`: new `action_fetch.go`; `import_guard.go`, `import_clone.go`
- `internal/config/`, `internal/store/`, the CI retention worker
- `internal/db/migrations/`

## Acceptance criteria

- [ ] With the default config no request leaves the server
- [ ] A private address, a redirect, `http://`, credentials in the address and this Instance's own address are each
  refused
- [ ] `import.allow_local_networks: true` does not loosen it
- [ ] A pack and an unpacked tree past the limit stop early, with the key named in the message
- [ ] A commit that no branch or tag reaches is refused though the host serves it
- [ ] Trees with `..`, `.git`, duplicate and empty names are refused
- [ ] A second fetch of the same SHA makes no request, and two at once store one copy
- [ ] Expiry deletes the row, then the object, and spares one in use
