# 01: Levels and approved contributors, enforced on creating

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Levels, Approved contributors, Where the check lives, Data)

## What to build

- Migration 216, models and store for levels, approved contributors and bans.
- `ContributionService.Check`, its refusal types and their sentences.
- The check in `PullService.create`, `IssueService.Create` and `DiscussionService.Create`, with the discussion handlers' own `CanWrite` removed.
- `403` with the sentence from the web forms, the API and `cz`.

## Files

- `internal/db/migrations/216_contributions.sql`, `internal/model/`, `internal/store/stores.go`
- `internal/service/pull_service.go`, `issue_service.go`, `discussion_service.go`, `services.go`
- `internal/handler/pull_handler.go`, `pull_new_page_handler.go`, `issue_handler.go`, `issue_page_handler.go`, `discussion_handler.go`, `discussion_page_handler.go`

## Acceptance criteria

- [ ] With no row, every path answers as before
- [ ] Each level lets through exactly the people the spec lists, an approved team's members included
- [ ] A refusal comes before any branch name is resolved, and is the same for a hidden and a missing branch
- [ ] A Workflow token with `pull-requests: write` passes every level; a fork Run's token is refused
- [ ] Admin mode passes and is audited; showing a button is not
- [ ] An approved contributor can't reopen a pull request on the page, by the API or in bulk
- [ ] A failed lookup refuses
