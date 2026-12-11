# 35: Show ahead/behind on forks and add Sync fork

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- Fork routes are only `GET/POST /{owner}/{repo}/fork` (`router.go:263,634`); `syncFork*` in `repo_service_push.go:252-279` updates base-repo PRs, the other direction

## User impact

Fork contributors must add a remote and push by hand to catch up with upstream.

## What to build

- [ ] Ahead/behind on the fork's home
- [ ] Sync fast-forwards, or merges with the existing merge code, and refuses on conflict
