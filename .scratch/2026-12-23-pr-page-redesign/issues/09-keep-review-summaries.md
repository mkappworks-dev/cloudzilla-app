# Keep every review summary, and reply to it

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 08

Spec: [../spec.md](../spec.md).

## What to build

When someone reviews twice, both summaries stay, each with its verdict and its replies.

## Scope

- `pull_reviews` keeps one row per reviewer and a second review overwrites its `body`, so replies can't hang from it.
  Submitting a review with a summary now also writes a comment holding the review's id and its verdict at that time
  (`review_id`, `review_state` on `comments`), in the same transaction.
- The migration does the same for summaries that exist, dated `submitted_at`, once per review.
- The page reads summaries from `comments` only, and nothing counts a review twice.
- A summary can be edited by its author but not deleted (`422`). Editing the latest one also updates
  `pull_reviews.body`, which the reviews API returns.
- Submitting sends one notification, as today, not one for the review and one for the comment.

## Acceptance criteria

- [ ] Approving after requesting changes shows both summaries with their own verdicts, and replies to the first are
      still there
- [ ] A review without a summary adds no comment
- [ ] The migration is tested on approved, dismissed and empty reviews, and when run twice
- [ ] `docs/pr-merge.md` explains why a summary is stored twice
