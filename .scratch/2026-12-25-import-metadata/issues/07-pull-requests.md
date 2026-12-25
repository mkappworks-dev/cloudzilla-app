# 07: Pull requests with their diffs

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Pull requests)

## What to build

- Fetch the head refs during the clone, and drop those above the floor.
- Open, closed and merged pull requests, with ranges, merge commit and one close or merge event.
- LFS objects of open heads.

## Files

- `internal/service/import_clone.go`, `internal/service/lfs_fetch.go`, `internal/service/pull_service.go`, `internal/service/import_records.go`

## Acceptance criteria

- [ ] Open, from a fork, closed with a deleted branch, merged, squashed: each shows its Files and Commits tabs
- [ ] An open pull request from a fork can be merged and starts no Run
- [ ] A closed one without its branch refuses to reopen with a clear message
- [ ] A push to an open pull request's branch updates it as usual
- [ ] Closing keywords in imported text link and close nothing
- [ ] The extra refs count toward `git.max_pack_bytes`
