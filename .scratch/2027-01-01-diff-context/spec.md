# Diff context: expand hidden lines, and one set of controls for every diff

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent

Roadmap stream 18. Docs to read first: [code-browser](../../docs/code-browser.md), [pr-merge](../../docs/pr-merge.md),
[private-branches](../../docs/private-branches.md), [code-navigation](../../docs/code-navigation.md).

| Branch              | Worktree                       | PR title                                                                                     |
| ------------------- | ------------------------------ | -------------------------------------------------------------------------------------------- |
| `feat/diff-context` | `.worktrees/feat+diff-context` | `feat(diffs): expand context and the pull request diff controls on commit and compare diffs` |

**(Q1)** to **(Q5)** refer to the decisions at the end.

## What exists today

| Diff                      | Expand | Split           | Hide whitespace | Wrap, single file, full width | File panel                 | Viewed                                  | Names |
| ------------------------- | ------ | --------------- | --------------- | ----------------------------- | -------------------------- | --------------------------------------- | ----- |
| Pull request, Files tab   | yes    | yes, default    | yes             | yes                           | list or tree, with a search | server, signed in, "changed since" state | yes   |
| Commit page               | no     | yes, not default | no              | no                            | flat list, with a filter   | browser only, everybody                 | yes   |
| Compare page              | no     | no              | no              | no                            | none                       | none                                    | yes   |
| New pull request, preview | no     | no              | no              | no                            | none                       | none                                    | no    |
| Edit conflict and preview | no     | no              | no              | no                            | one file                   | none                                    | no    |
| Wiki revision             | no     | no              | no              | no                            | one file                   | none                                    | no    |

Three things keep the pages apart:

- **Two tables.** The Files tab draws `prFileDiff` and `prFileSplitDiff`. The commit page draws
  `components.DiffHunkTable` and `DiffSplitTable`. The unified tables have different columns, so a row from the
  expander (`fragments.DiffExpansion`) doesn't fit the commit page.
- **Two scripts.** `pull-files.js` and `commit-diff.js` each have their own controls. The compare page has neither.
- **One endpoint.** `/fragments/{owner}/{repo}/pulls/{number}/expand` needs a pull request. `compareFiles` therefore
  sets `NewLines` to 0, which turns the expanders off.

`CodeService.ContextLines` already reads any commit through a `RefView`, so the reading side is mostly done. It has one
gap: it reads the whole file without a size limit. A crafted request can name a file that no diff would show.

## Problem Statement

- On a commit or a comparison, a reader sees three lines around a change. To see the function it is in, they have to
  open the file and find the place again.
- The same diff has different controls on each page. Somebody who hides whitespace on a pull request can't do it on a
  commit. The compare page has no controls and no list of its files.

## Solution

Every multi-file diff is drawn by the same parts: toolbar, file panel, file card and tables. The Files tab adds what
needs a pull request, which is conversations, the menu of changes and marks kept on the server. Commit and compare diffs
get expanders from one endpoint that names a commit.

## User Stories

1. As a reader of a commit, I want to show the lines around a change without leaving the page.
2. As somebody who compares branches, I want a list of the files, and to tick off the ones I have read.
3. As a reviewer, I want the layout I chose on a pull request to apply on a commit.
4. As a signed-out visitor to a public repository, I want the same reading controls.
5. As someone without access to a private branch, I get the same answer for its commits as for ones that don't exist.
6. As an administrator, I want expanding unable to read more than a diff may.

## Implementation Decisions

### Shared parts (Q1)

- The Files tab's file panel, View menu, file card and the two tables move out of `pages/pr_files.templ` and
  `pr_files_toolbar.templ` into shared components. They take a small view-model, not `PullFilesData`. A slot holds what
  only a pull request has: comment buttons, threads, the since-review note, the Conflict badge.
- The commit page's own `CommitFileDiff`, `FileOutline` and `commit-diff.js` go away. `DiffHunkTable` stays for the
  wiki and the edit pages, which have one file and no controls.
- `pull-files.js` splits in two: the shared controls, and what belongs to a pull request.
- The file card has one place for "why this file is collapsed", and the view-model one field for it. Large files use it.
  Stream 16's "Generated" and "Diff off" badges replace "Large diff" there. The pull request's slot can open a collapsed
  file, which stream 16 needs for one with an unresolved thread. Whichever stream merges second carries this over.
- "Collapse all" moves into the View menu, so the Files tab gets it as well.
- The card's "View file" link opens the file at the diff's new commit. For a fork's head it opens the fork's file.
- Without JavaScript every file is open and unified, as on the Files tab.

### Less above the diff

- **Commit:** the Checks card becomes a button in the header's line of details, such as "1 of 3 checks failed". It opens
  the list with its Details links. A commit without checks has no button.
- **Commit details:** two lines. The first has the author, the date and the signature, with Download on the right, where
  stream 15's buttons go too. The second has the full hash, the parents and the checks button.
- **Compare:** the commit list becomes a "2 commits" button beside "Able to merge". The count of files moves to the
  toolbar. The list still holds the latest 50, and says so. Each commit links to its page, in the fork for a fork's head.
- **Commit description:** a short one shows whole. One that is at least two lines over five is cut to five, with Show more.
  A script measures it, so without JavaScript it is whole.
- Checks and commits are `<details>`, like the Download menu, so they open without JavaScript. They scroll when long.
- The New pull request page keeps its commit list, because it has no toolbar and the form stands between.
- Stream 19 adds a link about a fork's pull request to the Files tab. It goes in the pull request's slot only.

### Defaults (Q2)

- One key, `cz:diff-view`, already holds the layout for both pages. Without a choice every page is split from 48rem up.
- Single file starts on in the Files tab, and off on commit and compare diffs. Each has its own key.
- Wrapping and full width are shared. Hide whitespace is not remembered, as today.

### Expanding

- `GET /fragments/{owner}/{repo}/commit/{sha}/expand` takes what the pull request route takes. `{sha}` is a full commit
  SHA, never a branch. An expander keeps working after a push, and no later version's lines can appear in the diff.
- The handler checks `CanRead`, then reads the commit with the viewer's `RefView` (`commitAt`). The file at `path` must
  have the hash `blob`, or the answer is `409`. A hidden commit, a missing commit and a missing path are the same `404`.
- **A fork's head** uses the fork's own route, as code navigation does. The fork's access and its private branches then
  decide. The base repository never answers for an object it doesn't hold.
- The pull request route stays, with its `at` check. Both share one parser and one response.
- **Limits.** `ContextLines` refuses a file over `maxDiffFileBytes` before reading it, on both routes. A file over
  `smallDiffBytes` takes a diff slot. Highlighting keeps its budget, and one request shows at most 100,000 lines.
  Commit expansion is limited to 120 requests a minute per person, by address when signed out.

| Case                    | What happens                                                                                                      |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------- |
| First hunk              | The row above it shows lines up, to line 1. There is no row when the hunk starts at line 1                        |
| Last hunk               | The row below it shows lines down, to the end of the file. There is no row when the hunk reaches the end          |
| Renamed file            | Lines are read at the new path. The header shows `old → new`                                                      |
| Added or deleted file   | The whole file is on screen, so there is nothing to expand                                                        |
| Binary, empty, too large | No expanders                                                                                                      |
| Merge commit, root commit | Same as the page: against the first parent, or the empty tree                                                     |
| Whitespace hidden       | A gap holds only lines that are equal on both sides. Hiding never changes a gap or its numbers                    |
| Sides that drift        | The gap's `delta` gives the old number. Rows hidden as whitespace still count, so later numbers stay those of the file |

Hide whitespace stays a display filter: it hides the pairs of lines that differ only in leading or trailing space. It
leaves a jump in the line numbers, as it does on the Files tab.

### Code navigation

It works on expanded lines without a change. The rows land inside the card that carries `data-symbols-new` and
`data-symbols-old`. An unchanged line asks about the new commit, as on the Files tab.

### Viewed (Q3)

- On commit and compare diffs the marks are in the browser, for signed-in and signed-out readers alike. There is no
  table, no route and no migration.
- **Commit:** the existing key `cz:commit-viewed:<sha>` and its format stay, so old ticks survive.
- **Compare:** the key names both repositories and both branches. Each path stores the old and the new blob. When either
  changes, the file opens again with the "Changed since you viewed" pill. A push that leaves the file alone keeps it.
- The 50 comparisons used last are kept, and older ones are dropped.
- The Files tab keeps its marks on the server. The two never mix.

### How much a comparison shows (Q4)

- The compare page follows the commit page: every file within the diff budget is drawn, and one over 400 changed lines
  starts collapsed.
- The preview on New pull request keeps its limit of 3,000 lines, because it is redrawn whenever a picker changes.

### Which diffs (Q5)

- Commit, compare and the New pull request preview get expanders. The preview gets no toolbar and no Viewed.
- Wiki revisions, the edit conflict and the edit preview stay as they are.

## Testing Decisions

- Handler tests for the new route, next to `pull_diff_expand_test.go`: first and last hunk, both layouts, a rename, a
  shifted `delta`, a wrong blob, a bad range, a short SHA, a branch name in place of the SHA, and a file over the limit.
- Private branches: the route in `TestPrivateBranch_NoRouteLeaksIt`. A fork with a private branch and a private fork
  answer as missing ones do.
- The expanders on a comparison with a fork point to the fork. Expanding copies no object into the base.
- The Files tab keeps its tests. Its HTML is compared before and after the move, on the same seeded pull request.
- A live check of viewed marks, whitespace with expansion, and names on expanded lines.
- Light and dark at 1440, 820 and 390, on real pages and mocks.

## Out of Scope

- Comments on commits or comparisons
- Viewed marks that follow an account between browsers for commits and comparisons
- A diff that ignores whitespace when it is computed
- A JSON API for context lines
- Image diffs (stream 23)

## Decisions

The user took every recommendation on 2027-01-01.

- **(Q1)** Commit and compare diffs use the Files tab's own toolbar, panel, cards and tables.
- **(Q2)** They start split, with all files showing. A stored choice wins.
- **(Q3)** Viewed marks for commits and comparisons live in the browser.
- **(Q4)** The compare page follows the commit page's rule. The New pull request preview keeps 3,000 lines.
- **(Q5)** The wiki and the edit pages stay as they are.
