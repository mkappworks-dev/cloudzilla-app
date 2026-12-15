# 02: Branch rows with last commit, ahead/behind, search and paging

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (Branches). Mock: [refs.html](../../../mockups/refs.html) (`#q=dependabot`; the capped and no-shared-history rows are in the data).

## What to build

- `CodeService.ListBranchPage(ctx, owner, repoName, defaultBranch, query, sort string, page, pageSize int)` returning
  `[]BranchRow`, the total matching and `HasMore`. Steps, in order: list branch names, filter by case-insensitive
  substring, sort (`updated`: tip committer time newest first, then name; `name`), pin the default branch first, slice the
  page, then read each page row's last commit and call `DivergenceMany`. The tip commit read is cached by tip hash so a
  re-sort doesn't re-read 1,000 commits. `ListRefs` and `ListRefsPeeled` are unchanged.
- `PageRefs`: read `q`, `sort` and `page` (page size 20; a page past the end shows the last), pass the rows to the
  template. A repository with no branch matching shows "No branches match “q”." with Clear search.
- `fragments.BranchesList` and `pages.Refs`: the search field and result count above the list, the pager below
  (`components.Pager`), and per row the last commit line and the divergence on the right, as in the mock: `3 ahead · 12
  behind`, `Up to date`, `Default branch`, `2,000+ behind` for a capped count, and "No shared history" when there is none.
  The row's name, default badge, commits link and Delete are unchanged. Every control is a plain GET.
- `CreateBranch` and `DeleteBranch` API handlers re-render the fragment for the `q`, `sort` and `page` the page sends as
  `hx-vals`; deleting the last row of the last page re-renders the previous page. The New branch dialog's "Create from"
  list still uses the full `ListRefs`.
- Update `mockups/refs.html` and `mockups/COVERAGE.md`; write the "Branches" section of `docs/code-browser.md`
  (rows, divergence base and cap, the sort, the query parameters).

- **New tag goes in a dialog, like New branch.** Move the inline tag form at the bottom of the Tags card in
  `refs.templ` into a `newTagDialog` built from `components.Dialog` (title "New tag", "Tag name", "Target" as a text
  input taking a branch, tag or full SHA, defaulting to the default branch, with the same `hx-post` to
  `/api/repos/{o}/{r}/tags`, `hx-target="#tags-list"` and close-on-success as the branch dialog). A "New tag" button
  sits right-aligned in the Tags header, the same as "New branch" in the Branches header; both show only to writers.
  Mock: `mockups/refs.html`.

## Acceptance criteria

- [ ] "New tag" in the Tags header opens a dialog; creating a tag closes it and refreshes the list; a refused name shows
      the error inside the dialog, as the branch dialog does
- [ ] Each row shows subject, author and time of the tip commit and the counts against the default branch; the default
      row says so and has no counts
- [ ] A 25-branch repository shows 20 and a working pager; `?q=` filters names; `?sort=name` orders by name
- [ ] Counts are computed only for the visible page (test with a counting `Divergence` seam)
- [ ] A capped count reads `N+`; a branch with no shared history says so and doesn't fail the page
- [ ] Deleting a branch on a filtered, paged list keeps the filter and page
- [ ] A reader sees no Delete or New branch; a private repository still 404s to anonymous
- [ ] Real page checked at 1440 in light and dark on a throwaway server, with the mock beside it
- [ ] A 200-branch repository on the 100k-commit harness renders in under 2 s cold (number in the comments)
