# PR ready and checks filters

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01, 02

Spec: [../spec.md](../spec.md).

## Scope

- `store.ListFilter`: `CI string`. In `list_filter.go` (pull table only) `ready` adds
  `pr.state = 'open' AND NOT pr.is_draft`; `ci:` compares an aggregate of the latest status per context for
  `pr.head_sha` in `commit_statuses` (`failing` if any failure or error, else `pending` if any pending, else `passing`;
  no rows matches none of the three). Read `commit_status_store.go` for the latest-per-context rule the CI badge uses and
  keep the two in agreement.
- Index: add one if the plan shows a scan of `commit_statuses` (`repo_id, sha`); next migration number, re-check after
  merging main.
- Status menu (Ready for review, Draft, Merged) on `/pulls` only: the repository list's Open tab already excludes drafts,
  so `is:ready` there is the Open tab. Checks menu (Passing, Failing, Pending, with the note "Pull requests
  with no checks match none of these.") on the repository list and `/pulls`, as in `mockups/my_pulls.html`; chips and
  the filter-aware empty state follow from `listquery`.
- `is:ready` on the Open tab's count rules: tabs stay unfiltered.
- Docs: `docs/api-reference.md` if a JSON list takes the qualifiers; `docs/list-pattern.md` cross-check.
- Standing mocks: `my_pulls.html`, `pulls.html`, `COVERAGE.md`.

## Acceptance criteria

- [x] `is:ready` returns open non-drafts; `ci:passing|failing|pending` match the CI badge on every row shown
- [x] A pull request without checks appears under none of the `ci:` values
- [x] Filtering and paging stay in SQL. No benchmark run: `ci:` is an `EXISTS` on `idx_commit_statuses_repo_sha`, so no
      new index was added
- [x] Works without JavaScript; back/forward and shared URLs reproduce the view
- [x] Standing mocks updated; verified at 1440 in light and dark
