# 28: Make the repo switcher's visibility check one query

Created: 2026-12-11
Category: bug
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: bug · Effort: M · Evidence: verified in code; not profiled

## Evidence

- `withRepoSubnav` (`internal/handler/base_page.go:108`) calls `Repo.ListByOwnerVisibleTo` on every repo page
- It loads all the owner's repos without LIMIT, then runs `CanRead` per repo: up to two queries per private repo (`repo_service.go:233-244`, `repo_service_access.go:13-38`)
- The same helper backs the profile, home, repo list API, package pages and language stats

## User impact

A member of an org with 500 private repos pays about 1,000 queries per page view on every code, issue and PR page.

## What to build

- [ ] Visibility filtered in SQL in one query
- [ ] Switcher list capped or loaded lazily
- [ ] Test asserting the query count stays constant as repos grow
