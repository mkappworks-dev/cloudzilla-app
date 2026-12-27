# 05: Pull requests and Stacks

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 02, 03, 04

Spec: [../spec.md](../spec.md) (Pull requests and Stacks)

## What to build

- `head_list_id` and `base_list_id`, set when a pull request is opened or its base changes.
- `pullVisibleTo`, and a viewer on `Pull.Get` and each lookup by number.
- Reviews, line comments, reactions, reviewers, assignees and CODEOWNERS.
- Stacks with hidden members: page, API, joining, and errors that don't name them.

## Files

- `internal/store/pull_store*.go`, `stack_store.go`, `reaction_store.go`
- `internal/service/pull_service.go`, `stack_service.go`, `pull_review_service.go`, `assignee_service.go`
- `internal/handler/pull_*.go`, `stack_handler.go`, `reaction_handler.go`

## Acceptance criteria

- [ ] Every route with a pull request number answers a hidden one as an unused one
- [ ] A pull request can't be opened on a commit its author can't see, or show a private commit through a visible pull
  request
- [ ] Opening one from a hidden branch, a hidden SHA, `refs/pull/N/head` of a hidden pull request, or a fork's hidden
  branch answers as for a missing branch, through `PullService` and the API; `head_list_id` and `base_list_id` are
  written by the same `INSERT`
- [ ] Merging, turning on auto-merge, and deleting or restoring the head branch answer 404 to a writer who can't see the
  pull request; an auto-merge whose owner lost their invite doesn't run
- [ ] A pull request between two lists needs both
- [ ] A visible pull request with a hidden Child merges, closes and restacks, and says nothing of it
