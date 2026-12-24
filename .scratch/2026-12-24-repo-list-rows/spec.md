# Repository lists line their facts up in columns

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Docs: [list-pattern](../../docs/list-pattern.md), [mockups](../../mockups/README.md).

Mocks: `pulls.html`, `issues.html`, `issues_closed.html`, `issues_filtered.html`, `discussions.html`, `discussions_answered.html`, `discussions_closed.html`, `actions.html`, `milestones.html`, `project.html`. They are approved and on this branch.

## Problem Statement

The account tabs line their facts up in columns. The same pull request in its repository's list is drawn differently: status, checks, reviewers and comments run together at the right edge and start at a different place on every row, so two rows are hard to compare. Issues, discussions and Actions have the same problem, milestones are separate cards, and projects have a layout of their own.

## Solution

Every repository list uses the account tabs' row: the title and its labels on the left, one fact per column on the right, headings above. Below `lg` the facts fold under the title.

## User Stories

1. As a maintainer, I want each pull request's status, checks and reviewers in fixed columns, so that I can scan down one of them.
2. As a maintainer, I want one status per pull request that names the first thing blocking it, so that I know what to do next.
3. As a triager, I want an issue's priority and milestone with its due date in the list, so that I can see what is late.
4. As a triager, I want bulk select to work as it does today.
5. As a reader, I want a merged or closed list to show when each pull request merged or closed.
6. As a reader, I want a discussion's category, participants and answered state in columns.
7. As a contributor, I want each run's branch, duration and start time in columns.
8. As a planner, I want milestones and projects as rows with their progress lined up.
9. As a phone user, I want every fact kept, under the title.
10. As a screen reader user, I want each fact to say what it is, because the visual headings are hidden from me.

## Implementation Decisions

- **This reverses one decision** of [Overview and account tabs](../2026-12-24-overview-and-account-tabs/spec.md), which kept the repository lists on the old shared rows. Search still uses those rows, because it mixes repositories and kinds.
- **One row per kind.** The account tabs and the repository lists share a component, so they cannot drift apart. A repository list leaves out the repository name, shows the author's avatar, and may be selectable.
- **Columns** after the title:

  | List          | Columns                                                               |
  | ------------- | --------------------------------------------------------------------- |
  | Pull requests | Status, Checks, Reviewers, comments, Opened (or Merged, Closed)       |
  | Issues        | Priority, Milestone, comments, Opened (or Closed)                     |
  | Discussions   | Category, Participants, Status, replies, Opened                       |
  | Actions       | Branch, Duration, Started                                             |
  | Milestones    | Progress, Due (or Closed), menu                                       |
  | Projects      | Progress, Updated, menu                                               |

- **Pull request status** uses the account tabs' order (`PullRowStatusOf`). "Review required" and the words beside the check count go; "N unresolved" moves to the line under the title.
- **Dates follow the tab.** The Merged and Closed tabs show the merge or close date. Today they show when the pull request was opened.
- **Issues** gain a milestone column from the milestones the page already loads. The due date shows on open issues only. The close reason moves to the line under the title.
- **Bulk select.** From `lg` the bar above the rows holds select-all and the column headings; below it, the "Select to triage" hint. Ticking a row still swaps it for the actions. A viewer who cannot write gets the headings alone.
- **Discussion status** is Answered or Locked, or both when both apply.
- **Milestones and projects** put the menu in the last column, and their card must not clip it. The Open and Closed badges on projects go, because the tab says it.
- **Commit statuses** on Actions keep their card per commit.

## Testing Decisions

Test through the router and rendered components, by content and not class strings: which status a pull request gets, which date each tab shows, what a reader and a writer see, and that a private milestone or issue stays hidden. Check each page against its mock in light and dark at 1440, 820 and 390.

## Out of Scope

- Search, Explore, topics and profiles.
- Code, Packages and Releases, whose content does not fit these columns.
- Sorting by clicking a heading.
- Sidebars, which have [their own spec](../2026-12-24-boxed-sidebars/spec.md).
