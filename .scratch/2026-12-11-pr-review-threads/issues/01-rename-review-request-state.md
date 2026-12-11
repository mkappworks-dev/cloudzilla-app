# 01: Rename the review request state

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

"Pending" now means a held review, so the stored state for "this user was asked to review" becomes `requested`. Nothing
changes on screen. This commit also carries `spec.md`, the tickets, the glossary entries and
`mockups/pr_review_options.html`.

- Migration: rewrite `pull_reviews.state` rows from `pending` to `requested` and replace the state check constraint.
- `model.PRReviewPending` → `PRReviewRequested`, and every reader follows: the review store's queries and method names,
  the raw `prv.state = 'pending'` SQL in the pull store's review-requested filter and the "involving me" query, the
  notification store's review-requested join, the account-deletion step that drops review requests,
  `submittedReviewCount`, and the reviewer sidebar and timeline in `pull_detail.templ`.
- `docs/api-reference.md` notes the JSON `state` value change; `docs/pr-merge.md` uses "review request".

## Acceptance criteria

- [ ] Requesting a reviewer stores `requested`; withdrawing deletes only a `requested` row; submitting replaces it
      (service tests)
- [ ] "Awaiting my review" and the attention list still find requested reviews (existing tests pass, renamed)
- [ ] The migration rewrites existing rows (migration test)
- [ ] No `PRReviewPending` remains, and no SQL compares a `pull_reviews` state to `'pending'` (`grep` scoped to
      `pull_reviews`, `prv.` and `rv.`; commit-status, secret-scan and device-grant `pending` stay)
- [ ] Deleting an account still drops its review requests (existing account-deletion test)
- [ ] Docs updated
