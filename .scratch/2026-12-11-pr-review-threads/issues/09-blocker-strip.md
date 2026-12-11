# 09: Blocker strip on every tab

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Blocker strip)

## What to build

- One function loads what the merge box reads (draft, mergeability, standing requests for changes, approval counts,
  required check counts); the Conversation tab and the pull request chrome both call it. A second function turns those
  inputs into the ordered blockers: Draft, Conflicts, Changes requested (with names), Failing checks, Review required
  (n of m), Waiting on checks.
- The merge box keeps its first-match state; its state always matches the strip's first item.
- The pull request chrome gets a `Blockers` field, filled on all four tabs for every viewer who can read the pull
  request, rendered as the compact row under the "wants to merge" line (L1 A), each item linking to its fix.
- A draft shows only "Draft". Nothing renders when ready, up to date, merged, closed, or when mergeability is
  unavailable and nothing else blocks.
- Mocks: L1 A into `pr.html`, `pr_files.html`, `pr_commits.html` and `pr_checks.html`. This ticket lands last: delete
  `mockups/pr_review_options.html`, then set ticket 42 to `done` if every ticket here is.

## Acceptance criteria

- [x] The blocker list for each combination of inputs, and its first item matching the merge box's state (table test)
- [x] The merge box output is unchanged for every state (existing `mergeability_box_test.go` passes)
- [x] All four tabs render the same strip for the same pull request (handler test)
- [x] `mockups/pr_review_options.html` is gone and no mock links to it
- [x] Mocks and real pages checked at 1440, light and dark (also 768 and 390)
