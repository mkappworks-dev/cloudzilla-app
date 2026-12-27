# 04: Git fetch and push

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Git transport)

## What to build

- The storer wrapper: advertisement, wants, haves, in both transports.
- The publish guard in `PushVet.Check` and as a `RefCheck` on every server-side move.
- The connectivity rule for objects a push names but doesn't contain, delta bases included.
- Inheriting a list on a new branch, with a message in the push output.
- `git push -o private`: the capability, reading the options, and private rows before the refs move.
- The answers for a hidden name, in a push and on the web and API.

## Files

- `internal/gittransport/storer.go`, `server.go`, `connectivity.go`
- `internal/handler/git_http.go`, `internal/ssh/server.go`
- `internal/service/push_vet.go`, `code_service_refs.go`, `release_service.go`

## Acceptance criteria

- [ ] Native git over HTTP and SSH: each row of the push table
- [ ] A want for a hidden commit, tree and blob is refused, and the answer is that of an object that doesn't exist
- [ ] A pack that names a hidden commit, tree, blob or delta base is refused
- [ ] `git push -o private` over HTTP and SSH: a new branch, two that build on each other, two that don't, an existing
  visible branch, a tag, a delete, an unknown option and a deploy key
- [ ] A push without options, and one from a client that never sends the capability, work as before
- [ ] A deploy key and an uninvited writer see no hidden name in any message
- [ ] A failed ref write leaves no private row, and no ref is ever visible in between
