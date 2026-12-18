# Fit list search hints at 390px

Created: 2026-12-18
Category: bug
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- Rewrite every `ListFilterData.Placeholder` (`internal/handler/list_query.go` incl. `closedIssuePlaceholder`,
  `account_list.go`, `notification_filter.go`, `discussion_page_handler.go`, and any other caller) to
  `Search, e.g. <qualifiers>` short enough to show whole in the search field at 390×844. Keep the qualifier each hint
  teaches: the closed tab keeps `close:not_planned`. Example targets: `Search, e.g. close:not_planned label:bug`,
  `Search, e.g. is:open author:@me`, `Search, e.g. reason:mention is:saved`, `Search, e.g. category:ideas
  author:daisy`. The board's client-side bar too, if it has a placeholder.
- The same strings in every standing mock that draws the bar (`issues.html`, `issues_closed.html`,
  `issues_filtered.html`, `pulls.html`, `my_issues.html`, `my_pulls.html`, `notifications.html`, `discussions.html`,
  `project_board.html`, and any other `grep -l list-filter-search mockups/*.html` finds).
- The commit history's search field (`historyFilterData` in `internal/handler/commit_history.go`, mock `commits.html`)
  and the other search fields #415 and #416 added (branches, stars, the admin user list), real and mock.
- Tests asserting the old strings are updated; `docs/list-pattern.md` notes the hint length rule.

## Acceptance criteria

- [x] On every list with the bar, real page and mock, the placeholder is not truncated at 390px (scripted check:
      the input's `scrollWidth <= clientWidth` with the value empty, measured on the placeholder via canvas
      `measureText` against the input's content width), and at 768 and 1440
- [x] Mock and real strings are identical (scripted compare of the placeholder per page)
- [x] Verified at 390, 768 and 1440 in light and dark
- [x] `npm run fmt:check` passes

## Comments

**Claude, 2026-12-18.** The field does not take the full row at 390px: the first filter menu shares it, leaving 194-208px
of text (203px on the inbox, 194px on the board), and about 198px at 768px beside every menu. The two-qualifier example
targets measure 216-253px, so each hint names one qualifier except the default lists' `is:open author:@me` (190px):
`close:not_planned`, `repo:owner/name`, `reason:mention`, `category:ideas`, `assignee:daisy`. `docs/list-pattern.md`
records the ~31-character budget. The live check also found `mockups/my_pulls.html` threw a syntax error (the row
template lost its closing line in #412), so its bar never drew; the line is restored.

**Claude, 2026-12-18.** #415's commit history hint, `Search messages, or filter: author:daisy since:2026-05-01`,
measured 346px against 296px of text at 390px, so it was cut off on phones. It is now `Search, e.g. author:daisy
since:2026-05-01` (256px) in the handler and `mockups/commits.html`. That field takes its own row on a phone, so the hint
keeps two qualifiers; `docs/list-pattern.md` says so. The other new fields fit at 390, 768 and 1440 in both themes and
match their mocks: `Search branches`, `Name or description` (stars) and `e.g. alice` (admin users).
