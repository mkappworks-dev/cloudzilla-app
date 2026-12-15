# PR rows: branch and review state on both lists

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `components.PRListRowData`: add `HeadBranch`, `BaseBranch`; draw `head → base` in the meta line (mono, `truncate`,
  `title="head into base"`), as in `mockups/my_pulls.html`.
- `PageAccountPulls` and `account_pulls.templ`: render each row with `components.PRListRow` (`ShowRepo: true`) instead of
  the inline markup, and delete `pullCIBadge` and the duplicated row. Pass `ReviewState` (`approved` or
  `changes_requested` only: "review required" depends on each repository's branch rules, which this list doesn't load,
  matching the `review:required` option the list already drops) and the CI counts it already loads.
- Batch the review states for the page's pull requests in one query (no per-row query), next to
  `PullReview.ListReviewersByPullIDs`.
- The repository list passes the branches too (`pull_page_handler.go`).
- Standing mocks: `mockups/my_pulls.html`, `mockups/pulls.html`, `mockups/COVERAGE.md`.

## Acceptance criteria

- [ ] Both lists show `head → base`; a long branch truncates without wrapping the row
- [ ] `/pulls` shows Approved / Changes requested on open, non-draft rows with that state, and no extra query per row
- [ ] `/pulls` and the repository list render rows from the same component
- [ ] Standing mocks updated; verified at 1440 in light and dark on a throwaway server
