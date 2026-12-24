# Pull request list lines up in columns

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Mock: `pulls.html`.

## What to build

Extend `AccountPullHead` and `AccountPullRow` in `components/account_rows.templ` to serve both lists, and rename them now that they are not only the account's. New for the repository: no repository name, an author avatar, search highlighting, the checkbox and its bulk state. `pages/pulls.templ` uses them in place of `PRListRow`, which stays for Search without its bulk fields.

`BulkSelectHead` in `components/bulk_select.templ` takes the column headings. Issues still use it until ticket 02, so a caller without headings must keep today's bar.

`pull_page_handler.go` sends the merge or close date on those tabs.

## Acceptance criteria

- [ ] Each row shows one status, chosen in the same order as `/pulls`
- [ ] The Merged and Closed tabs show the merge and close dates under a matching heading
- [ ] Stack chip, labels, branches and "N unresolved" still show, and matched search text is still marked
- [ ] Opening the reviewers list or ticking a box does not open the pull request; clicking elsewhere on the row does
- [ ] Select-all, the bulk menus and the `x` and `j`/`k` shortcuts work as before
- [ ] A reader sees headings and no checkboxes
- [ ] `/pulls` and Search look the same as before
- [ ] `docs/list-pattern.md` describes the new rows in "Pull request rows", "People on a row" and "Select many"
- [ ] Matches its mock in light and dark at 1440, 820 and 390, with no sideways scroll
