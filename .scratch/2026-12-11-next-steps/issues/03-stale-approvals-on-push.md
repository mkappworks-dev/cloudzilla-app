# 03: Dismiss or ignore approvals given before the latest push

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: bug · Effort: M · Evidence: verified in code

## Evidence

- `internal/store/pull_review_store.go:227-234` `CountApprovals` counts every `approved` row with no head SHA
- `pull_reviews` has no commit column (`023_create_pr_reviews.sql`); the only `UPDATE` is the manual dismiss
- `internal/service/branch_protection_service.go:172-180` lets an old approval satisfy `require_review_count`

## User impact

An author can collect the required approvals, push unrelated code, and merge. Required reviews protect less than they claim.

## What to build

- [x] Reviews record the head SHA they were submitted against
- [x] A branch protection flag (default on for new rules) makes approvals on an older head not count, and the merge box says so
- [x] Service test: approve, push, merge is blocked; re-approve, merge passes
- [x] `docs/pr-merge.md` describes the rule

## Comments

Claude, 2026-12-11: the flag is `ignore_stale_approvals` (migration 152): stale approvals stop counting rather than
being dismissed, so an approval counts again if the head returns to its commit. Reviews record the `head_sha` the
review dialog was rendered with (or the cached head), so a push between page load and submit can't be approved by
accident. Existing rules keep the old behaviour; the create form and API default new ones to on, and a PATCH without
the field keeps it. The PR list's "approved" badge counts the same way as `CheckMerge` and the merge box. Migration
number: `tech/selfhost-ops` and `feat/notify-the-right-people` also add a 152; whichever merges later renumbers.
