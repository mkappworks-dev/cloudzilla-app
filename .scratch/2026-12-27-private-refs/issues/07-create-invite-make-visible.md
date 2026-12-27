# 07: Create, invite, make visible

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 03, 04, 05

Spec: [../spec.md](../spec.md) (Creating, sharing and making visible; API; Audit)

## What to build

- The API routes, then the pages from the mock.
- Create private, make private with the Stack above, invite, remove, make visible, delete and restore.
- The rules for the default branch and pull mirrors.

## Files

- `internal/router/router.go`, `internal/handler/invite_list_handler.go`, `ref_handler.go`
- `internal/service/invite_list_service.go`
- `internal/view/pages/`, `internal/view/viewmodels_repo.go`

## Acceptance criteria

- [ ] Only the creator with write access and managers manage a list; OAuth and Workflow tokens are refused
- [ ] Someone who can't read the repository can't be invited, and the answer doesn't depend on whether the account
  exists more than today's collaborator form does
- [ ] An invite sleeps and wakes with repository access, by team, SCIM and SAML group changes
- [ ] Make visible leaves merged and closed pull requests hidden
- [ ] Pages match the mock in light and dark at 1440, 820 and 390
- [ ] In a public repository, the clone menu tells a viewer who sees a private branch to use SSH, or
  `http.<url>.proactiveAuth basic` over HTTPS
