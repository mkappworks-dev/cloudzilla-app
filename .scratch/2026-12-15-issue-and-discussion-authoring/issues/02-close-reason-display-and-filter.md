# Show the close reason and filter by it

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- Row icon: `components.IssueListRowData` gains `CloseReason`; `issueStateIcon` draws a circle with a slash for
  `not_planned` (muted colour, `role="img"`, `aria-label="Closed as not planned"`) and today's check circle otherwise.
  Every `IssueListRow` caller passes it: the repository list (`issues.templ`), `account_issues.templ`, the dashboard
  lists and search results.
- The row's meta verb reads "closed as not planned" for `not_planned` (`issueStamp`), "closed" otherwise.
- Header badge: `components.IssueStateBadge` takes the reason; `not_planned` renders a muted "Closed · not planned",
  `completed` stays "Closed". Pinned cards on the list say "closed as not planned" in their state text.
- Timeline: the close event's icon is muted with the slash for `not_planned` (`issueEventVariant` and the icon in
  `timeline.templ`); the verb already exists.
- Filter: `listquery` key `close` with values `completed` and `not_planned` (an invalid value stays free text); `Query`,
  `String()` (after `is:`), `With`, `Without`, `Has` and `HasFilters` handle it; `store.ListFilter.CloseReason` adds
  `AND close_reason = $N` to the issue list and search, and implies closed. The closed tab's search placeholder hints
  `close:not_planned`. A pull request list ignores it.
- Standing mocks: `issues_closed.html`, `issue_detail_closed.html` (`?reason=not_planned`), `COVERAGE.md`.
- `docs/` where the list qualifiers are documented.

## Acceptance criteria

- [ ] A not planned issue shows the slash icon and verb on every list that shows issue rows, and the badge and timeline
      icon on its page; a completed one is unchanged
- [ ] The state is not carried by colour alone (shape plus accessible name)
- [ ] `close:not_planned` and `close:completed` filter in SQL, round-trip through `listquery`, and survive paging and
      the chip row; `close:x` stays text; tests added
- [ ] Standing mocks updated; verified at 1440 in light and dark
- [ ] `npm run fmt:check` passes
