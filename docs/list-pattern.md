# List pattern: filter, act per row, select many

One pattern for every list a user triages: the issue, pull request and discussion lists, `/pulls` and `/issues`, the
notification inbox and the project board. A list has up to three parts; use the shared piece for each.

## Filter

A search field that takes [qualifiers](../GLOSSARY.md), filter menus, removable chips, a result count and "Clear
filters" (`components.ListFilterBar`, built by `listFilterData` in `internal/handler/list_query.go`).

- The state is one `q` string plus `page`. `internal/listquery` is the only place these lists' `q` is parsed or written:
  `Parse`, `String` (canonical, so equal filters give equal URLs), `With`, `Without`, `Has`. A token that is not a
  qualifier with a valid value stays free text, and `Unrecognized` explains the near-misses.
- Qualifiers: `is:` (`open closed answered draft merged ready saved`), `close:` (`completed not_planned`, issues only;
  it implies `is:closed`), `category:` (a discussion category by name; an unknown name is searched as text), `author:`,
  `assignee:`, `label:`, `milestone:`, `no:`, `review:`, `ci:`, `reviewer:`, `mentions:`, `repo:`, `reason:`, `sort:`. A
  list honours the ones that make sense for it and strips the rest with a notice (`foreignQualifiers` for another kind
  of list's `is:answered`, `category:` and `close:`; `accountListQuery`).
- Every control is a plain GET (a form or a link), so a filtered list works without JavaScript and every view has one
  shareable address. The menus' forms send `f` (the query minus what the control sets) and `v`; `redirectListForm` turns
  them into the canonical `?q=`.
- Below `lg` every menu but Sort (`ListFilterMenu.Sort`) folds into one Filters disclosure beside Sort, badged with the
  number of menus that have a choice; the menus repeat inside it as accordion sections that name their value ("Author ·
  @me"), under a copy of the active chips. A sticky Done button closes the panel and submits a changed section. Below
  `sm` the field also takes its own row. Chips stay under the controls.
- The order is not a filter: it shows on the Sort button ("Sort · Recently updated") when it isn't the default, never as
  a chip.
- The placeholder is `Search, e.g. <qualifier>` (`Search, e.g. close:not_planned`), at most about 31 characters: at
  768px the field shares its row with all the menus and has about 200px of text. Name the one or two qualifiers worth
  discovering on that list; the full list lives here, not in the hint. A standing mock carries the same string. The
  commit history's field takes its own row on a phone (about 296px of text), so its hint names two:
  `Search, e.g. author:daisy since:2026-05-01`.
- Filtering and paging run in SQL (`store.ListFilter`). A repository's issue and pull request tabs count under the
  filters (`filteredTabCounts`, one count query per other tab while a filter is set); the account lists' and the
  discussions' tab counts stay unfiltered.
- The account lists (`/pulls`, `/issues`) always show one selected scope and one selected state. **All** is selected
  when no `@me` qualifier applies and counts everything that involves the viewer; `is:ready` and `is:draft` keep Open
  selected; `is:merged` adds a Merged tab. The scopes and the states are two strips, and below `sm` the scopes become a
  picker beside Open and Closed (`accountListTabs`).
- A client-only surface, such as the project board, applies the same grammar in the browser and keeps `q` in the URL
  hash.
- Commit history has a second filter bar, `components.HistoryFilterBar`, with its own parser, `internal/commitquery`
  (the same grammar; `author:`, `since:`, `until:`, `merges:` and message text). It reuses the `ListFilterData` and
  `ListFilterChip` shapes, marks each active menu with its number of filters, folds its menus into `?q=` with
  `redirectHistoryForm`, and scans git history with a cap instead of SQL; see
  [Commit history](./code-browser.md#commit-history).

## Act per row

A row's own actions are icon buttons that appear on hover or focus and stay visible on touch. Each has an `aria-label`,
a tooltip naming its shortcut, and is disabled with a reason when it cannot apply to that row.

- An action POSTs with the list's `q` and `page` (`hx-post` to `/api/v1/...` plus the query) and the response swaps the
  whole list container back (`NotificationsInbox` into `#notifications-view`), so the view stays where the caller was.
- The row action and its bulk form share one server endpoint: a row posts one id, the bar posts the selected ids.

## People on a row

Initials repeat and touch has no hover, so people are never told apart by initials alone. `components.AvatarStack` draws
a pull request's reviewers, a discussion's participants and a card's assignees: one person as avatar and handle, more as
initials that open a list of names. A row's column heading says who they are and board cards have no room to, so the
stack names the role to screen readers only. The list opens in the flow, because rows and board columns clip a popover.
`components.AccountChip` is the avatar and handle on its own. The ghost has no profile, so its chip is not a link.

A sidebar has the room and the context a row lacks, so its participants, contributors and an organization's people are
avatars alone in one row (`components.SidebarPeople`): six, then "+N", each with a tooltip and an accessible name. One
person alone keeps the name, and so do assignees, who wrap in a row, and reviewers, who take a line each for their
status.

A control can't sit inside a link, so a row with a stack stretches its title's link over the row
(`after:absolute after:inset-0`). The stack sits above it, and so does text whose tooltip matters (`relative z-10`), as
an untabbable link to the same page.

## Pull request rows

`components.PullTableRow` draws a repository's pull requests and `/pulls`, under the headings of `PullTableHead`. From
`lg` it is a grid with one fact per column; below that the facts fold under the title and the headings go, so each fact
also says what it is to a screen reader. A repository's list leaves out the repository name and shows the author's
avatar (`ShowRepo` off). Search keeps the stacked `PRListRow`, because it mixes repositories and kinds.

A draft is an open pull request on every list: the Open tab counts it, and the Status menu's `is:ready` and `is:draft`
narrow that tab.

- **Status** is one badge, the first thing that stops the merge (`PullRowStatusOf`): Draft, Conflicts, Changes
  requested, Checks failed, Checks running (approved, checks unfinished), Approved, else Awaiting review. It never says
  a pull request can merge, since that depends on branch rules a row doesn't load. Conflicts means head and base changed
  the same path, from `CodeService.Mergeability`, memoized per (repository, base tip, head tip), so a list pays one
  in-memory merge per open pull request per push; a check that fails draws nothing.
- **Checks** is how many passed, from every status on the head commit, as the `ci:` filter reads them; `ci:none` (**No
  checks**) finds the heads with none.
- **N unresolved**, under the title, counts open review threads with a published comment
  (`PullReviewThreadStore.CountUnresolvedByPullIDs`, one query per page). It never blocks a merge by itself.
- **The date** in a repository follows the tab: Opened, Merged or Closed. `/pulls` shows Opened, or Updated when sorted
  by it.

## Issue rows

`components.IssueTableRow` does the same for a repository's issues and `/issues`. The milestone comes from the list the
page already loads, matched by `MilestoneID`, with its due date on open issues only, amber when it is near. A closed row
in a repository says Completed or Not planned under the title. Search keeps the stacked `IssueListRow`.

## Milestones and projects

`planningRow` draws both, with one progress cell (`planningProgress`): the bar, and its counts below. A milestone or
board with nothing in it says so instead. Their card isn't `overflow-hidden`, because the last row's menu opens past its
edge.

## Select many

A checkbox per row swaps the list header for a selection bar that carries the same actions.

- With nothing ticked, the bar holds select-all and the column headings; below `lg`, select-all and "Select to triage".
  A viewer who can't write gets the headings alone (`PullTableHead` or `IssueTableHead` with no bulk data).
- Select-all covers the page; where the list pages, "Select all N" sends `all=1` and the server resolves the whole
  filtered set from the same `q`, never from ids the browser holds.
- A bar action that toggles (Save and Unsave) reads the whole selection: the second state shows only when every selected
  row already has it.
- Other users' ids are ignored. The two implementations (`BulkSelect` for issues and pull requests, the inbox's own bar)
  stay separate components; they must keep the same copy, keyboard rules (`x` selects the focused row) and
  `aria-label`s.

## Adding a list

1. Parse `q` with `listquery`; strip qualifiers the list cannot honour and say so.
2. Build `ListFilterData`; render `ListFilterBar` and the filter-aware empty state ("No … match these filters." and
   Clear filters).
3. Put row actions on the row, bulk actions on the bar, both through one endpoint that takes `q`, `page`, `ids`, `all`.
4. Mock the layout in `mockups/` first and keep the standing mock in step.

## The discussion list

`PageDiscussions` honours free text (title and body, not replies), `is:` (`open answered closed`), `category:`,
`author:`, `label:` and `sort:` (`newest oldest updated comments`, where `updated` is the last reply and `comments` the
reply count), and drops every other qualifier. The category pills and state tabs are links built with `With` and
`Without`, so they keep the rest of `q`; the menus are Author, Label and Sort (`discussionFilterData`). The old
`?state=` and `?category=<id>` addresses redirect to their `?q=`. Tab and pill counts ignore the filter.

`discussionRow` lays each one out in the same columns as the other lists: category, participants, status, replies and
the day it was opened. Status is Answered, Locked, or both.
