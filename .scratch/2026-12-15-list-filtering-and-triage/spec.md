# List filtering and triage

Created: 2026-12-15
Category: enhancement
Status: done

Parent: "Feature gaps" 3, 4 and 7 (project board filters) in the wave 10 re-score of
[the UI/UX audit](../2026-11-06-uiux-desktop-9.5/audit.md). Earlier work:
[issue-pr-list-filters](../2026-11-06-issue-pr-list-filters/spec.md) (the filter bar and `listquery`). Docs to read first:
[notifications](../../docs/notifications.md), [htmx-patterns](../../docs/htmx-patterns.md). Vocabulary: [GLOSSARY.md](../../GLOSSARY.md).

Design: layouts are mocked in `mockups/` (`my_pulls.html#q=is:ready+ci:passing`, `notifications.html#q=is:saved`,
`project_board.html#q=label:ui`), checked at 1440 in light and dark. The standing mocks lead the code until the tickets
land; each ticket's PR keeps its mock and the page in step.

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/list-filtering-and-triage` | `.worktrees/feat+list-filtering-and-triage` | `feat(lists): readiness and checks filters, notification save and search, board filters` |

One PR for every ticket below, settled with the maintainer on 2026-12-15. Each ticket is one or more commits on the
branch; tick its criteria and set `Status: done` in the commit that finishes it.

## Problem Statement

The audit ranked three list gaps. Rereading the code on 2026-12-15 shows part of each is already built, so this spec
covers what remains:

- **Pull requests.** The repository list and `/pulls` already have the filter bar, `review:` and, on the repository
  list, a review-state badge and CI badge. Left over: `/pulls` draws its own row markup, so it shows no review state and
  neither list shows the branch; no list can ask for "ready to review" or filter by checks.
- **Notifications.** The inbox already has per-row Mark as read and Unsubscribe, a selection bar, four reason chips and
  keyboard shortcuts. Left over: no way to keep a thread for later (the 90-day sweep deletes read notifications), no
  repository filter, and no search.
- **Project board.** No filter at all. A board with 40 cards is read by scanning every column.

## Solution

One pattern, **filter, act per row, select many**, written down once (`docs/list-pattern.md`, ticket 01) and applied to
the three lists. The pattern has three parts:

1. **Filter.** A search field that takes qualifiers, filter menus (`components.ListFilterBar`), removable chips, a
   result count and Clear filters. The state is one `q` string in the URL. Server lists parse it with `listquery`; the
   board, which already holds every card, applies the same grammar in the browser.
2. **Act per row.** The row's own actions are icon buttons that appear on hover or focus and are always visible on touch.
   An action POSTs with the list's `q` and `page`, and the response swaps the list container back in place.
3. **Select many.** A checkbox per row swaps the list header for a selection bar with the same actions, with
   select-all-on-this-page and, where the list pages, select-all-across-pages resolved on the server against the same
   filter.

Where each list lands:

| List | Filter | Act per row | Select many |
| --- | --- | --- | --- |
| Repository pull requests | adds `ci:` and a Checks menu (`is:ready` is its Open tab) | none (open the row) | unchanged: the existing bulk bar |
| `/pulls` | adds `is:ready`, `ci:`, Status and Checks menus; rows become `PRListRow` with branch and review state | none | none (see decisions) |
| Inbox | `q` with `repo:`, `reason:`, `is:saved`, free text; Reason and Repository menus replace the reason chips | Mark as read, **Save**, Unsubscribe | adds Save and Unsave to the existing bar |
| Board | search, Assignee, Label, Type menus, client-side | existing card menu | none |

## Decisions (grilled with the maintainer 2026-12-15)

- **Ready means open and not a draft.** `is:ready` is a state qualifier beside `is:open|draft|merged|closed`.
  Approvals and mergeability are not part of it: a per-row conflict probe is too costly for a list, and "approved" is
  already `review:approved`.
- **`ci:passing|failing|pending`** filters on the head commit's checks. A pull request with no checks matches none of
  them. It is computed in SQL from `commit_statuses` for the head SHA, so it pages like every other filter.
- **Branch on rows** is `head → base`, in the meta line of `PRListRow`, so both lists show it.
- **Save is a per-thread star that outlives the sweep.** A saved thread stays in a Saved view and the retention sweep
  never deletes its notifications, so a saved thread is findable until it is unsaved. Rows that name no thread
  (`repo_transfer`, system events) cannot be saved, as they cannot be unsubscribed from.
- **The inbox moves to `ListFilterBar`.** Reason chips go; Reason and Repository become menus. The sidebar keeps Inbox,
  Unread and Read and gains Saved. `is:saved` and the Saved item are one view.
- **The board filters in the browser.** It already loads every card for drag and drop. The state lives in the URL hash
  (`#q=assignee:daisy label:bug type:pull`) so a filtered board can be shared. Menus combine as AND across menus and OR
  within one (a card matching any chosen assignee and any chosen label).
- **Dragging is paused while a filter is active.** Drop positions are computed against the whole column, which a
  filtered column hides. The card's Move menu still works and appends to the column's end.
- **No bulk on `/pulls` and none on the board.** `/pulls` spans repositories where the viewer may not be a writer, and a
  board card's row action is the drag. Left for a later spec if asked for.
- **Out of scope**: saved searches (the URL is the saved search), a Save in the thread's own sidebar, notification
  snooze, filtering the board server-side, merge-conflict readiness.

## Design

- `internal/listquery`: `ready` and `saved` join the `is:` states; new keys `ci:` and `reason:`. The parser, `String()`
  and `Without` stay the only place a `q` is read or written.
- `store.ListFilter` gets `CI`; the pull list predicate for `ready` is `pr.state = 'open' AND NOT pr.is_draft`.
- Saved threads: table `saved_threads(user_id, repo_id, subject_kind, subject_id, created_at)`, unique on the four, so
  later notifications on the thread stay saved. `DeleteReadBefore` skips notifications whose thread is saved.
  `ListThreadPage` and `CountThreads` take a typed filter (`state`, `reason`, `repo`, `text`, `saved`) in place of the
  `filter, reason` string pair.
- Inbox endpoints (`done`, `unread`, `unsubscribe`, new `save` and `unsave`) read `q` and `filter` the same way the page
  does, so `all=1` resolves the whole filtered set.
- Shared view pieces: `PRListRow` gains `HeadBranch`, `BaseBranch`; `ListFilterData` is built for the inbox by a handler
  helper beside `listFilterData`.

## Tickets

1. `01-list-qualifiers-and-pattern-doc` — parser additions, glossary, `docs/list-pattern.md`. No UI.
2. `02-pr-rows-branch-and-review` — branch on `PRListRow`; `/pulls` uses it and shows review state.
3. `03-pr-ready-and-checks-filters` — `is:ready`, `ci:`, a Status menu on `/pulls`, a Checks menu on both lists. Blocked by 01, 02.
4. `04-notification-save` — saved threads, sweep exemption, row and bulk Save, the Saved view. Blocked by 01.
5. `05-notification-filter-bar` — inbox on `ListFilterBar`: search, Reason and Repository menus. Blocked by 01, 04.
6. `06-board-filters` — client-side board filter. Blocked by 01.

## Verification

Per ticket, on a throwaway server (seed with `cloudzilla seed`; sign in as the seed superadmin). Server lists tested with
and without JavaScript, back/forward and shared URLs. Checked at 1440 in light and dark, the mocks and the real pages.
SQL for `ci:` and the inbox filter is benchmarked with the large-repo harness against the unfiltered list.
