# 03: Bans

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Bans; Q11 to Q14)

## What to build

- Role capped at reader for a banned account, in `EffectiveRole`, `teamGrants` and the other SQL role checks.
- The ban check on what needs only read access.
- Fork heads that stop following, and catch up when the ban is lifted.
- Who may ban whom, and the audit entries.

## Files

- `internal/store/repo_store.go`, `issue_store.go`, `pull_store.go`
- `internal/service/repo_service_access.go`, `repo_service_push.go`, `attachment_service.go`, `workflow_run_review.go`
- `internal/handler/git_http.go`, `internal/ssh/`

## Acceptance criteria

- [ ] A banned writer is refused over HTTP, SSH, LFS, the package registry, the web editor and the API
- [ ] A banned stranger can read, clone, fork, star and watch, and nothing else
- [ ] A banned admin can't manage; only the repository's owner can ban one
- [ ] The owner, an organization owner and oneself can't be banned
- [ ] A push to a banned author's fork moves no pull request in the base; lifting the ban moves it
- [ ] A private issue isn't listed for a banned writer
- [ ] Auto-merge that a banned person armed doesn't fire
