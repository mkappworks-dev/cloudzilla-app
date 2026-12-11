# 03: Dismiss or ignore approvals given before the latest push

Created: 2026-12-11
Category: bug
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: bug · Effort: M · Evidence: verified in code

## Evidence

- `internal/store/pull_review_store.go:227-234` `CountApprovals` counts every `approved` row with no head SHA
- `pull_reviews` has no commit column (`023_create_pr_reviews.sql`); the only `UPDATE` is the manual dismiss
- `internal/service/branch_protection_service.go:172-180` lets an old approval satisfy `require_review_count`

## User impact

An author can collect the required approvals, push unrelated code, and merge. Required reviews protect less than they claim.

## What to build

- [ ] Reviews record the head SHA they were submitted against
- [ ] A branch protection flag (default on for new rules) makes approvals on an older head not count, and the merge box says so
- [ ] Service test: approve, push, merge is blocked; re-approve, merge passes
- [ ] `docs/pr-merge.md` describes the rule
