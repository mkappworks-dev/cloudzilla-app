# Show the close reason and filter by it

Created: 2026-12-15
Category: enhancement
Status: done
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
- Added after review: project board cards load the linked issue's close reason and show the muted badge; global search
  (`/search`) reads `close:completed|not_planned`, narrowing issues to closed ones with that reason (alone, it lists every
  such issue); `is:answered` and `category:` on issue and pull request lists, and `close:` on pull request lists, are
  ignored with a notice (`foreignQualifiers`); a CHECK constraint keeps `close_reason` to the two values.

## Acceptance criteria

- [x] A not planned issue shows the slash icon and verb on every list that shows issue rows, and the badge and timeline
      icon on its page; a completed one is unchanged
- [x] The state is not carried by colour alone (shape plus accessible name)
- [x] `close:not_planned` and `close:completed` filter in SQL, round-trip through `listquery`, and survive paging and
      the chip row; `close:x` stays text; tests added
- [x] Standing mocks updated; verified at 1440 in light and dark
- [x] A not planned issue's card on a project board shows the muted badge; test
- [x] `close:` filters issues in global search, implying closed, alone or with words; tests and a docs line
- [x] `is:answered`/`category:` on issue and pull request lists, and `close:` on pull request lists, are dropped with a
      notice naming the list they apply to; tests
- [x] `close_reason` accepts only `completed`, `not_planned` or NULL (migration 169); test
- [x] `npm run fmt:check` passes

## Comments

**Claude, 2026-12-15:** Review follow-ups: the project board card now passes the close reason to the badge, `/search`
honours `close:`, other kinds of lists ignore `is:answered`, `category:` and `close:` with a notice instead of silently
or blaming notifications, and migration 169 adds the CHECK constraint (167 is left as shipped).
