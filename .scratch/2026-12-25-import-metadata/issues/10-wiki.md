# 10: Wiki history and page names

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Wiki)

## What to build

- Clone the wiki through the guard, put it on `main`, add the adapting commit, move it into place.

## Files

- `internal/service/import_clone.go`, `internal/service/code_service_wiki.go`, `internal/service/repo_dirs.go`

## Acceptance criteria

- [ ] Page history, authors and dates survive
- [ ] `Setup (v2)` and `guides/setup` open under their new names, links to them work, and two names that collide both survive
- [ ] Hostile tree entries (`..`, `.git`, symlinks) are never served or written outside the repository
- [ ] A page saved here first is not overwritten
- [ ] The wiki counts toward the quota
