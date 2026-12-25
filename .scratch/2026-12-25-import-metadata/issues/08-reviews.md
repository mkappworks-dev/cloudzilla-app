# 08: Reviews and Review threads

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 07

Spec: [../spec.md](../spec.md) (Reviews)

## What to build

- One verdict per outside reviewer, summaries as comments, Review threads with replies and resolved state.
- GitLab approvals and discussions mapped to the same shapes.

## Files

- `internal/service/import_records.go`, `internal/service/review_thread_anchor.go`, `internal/store/pull_review_store.go`

## Acceptance criteria

- [ ] A thread shows on its line; one whose line has gone is outdated and readable
- [ ] Two reviewers with several reviews each give two verdicts and all summaries
- [ ] A suggestion can't be applied
- [ ] A new review here by an account replaces its claimed row and counts
