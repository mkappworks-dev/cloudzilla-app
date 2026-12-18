# Commit diff navigation

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Parent: feature gap 3 of the wave 11 re-score ([audit](../2026-11-06-uiux-desktop-9.5/audit.md), "Commit diff
navigation"). Docs to read first: [code-browser](../../docs/code-browser.md) (Commit page, Syntax highlighting),
[mockups](../../mockups/README.md).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/commit-diff-navigation` | this T3 worktree | `feat(code): per-file collapse, split view and file outline on commit diffs` |

One PR, one commit per ticket. Tickets 02–04 change `components/diff_table.templ` and the diff CSS in
`tailwind/input.css`, which `feat/phone-layouts` also changes for phone wrapping: they start only after that branch
merges into `origin/main`, on a branch rebased onto it.

## Problem Statement

A pull request's Files tab lets a reviewer collapse a file, switch between unified and split diffs and tick files off
as viewed. A commit page has none of it: every file renders expanded in one unified table, so a commit with a 3,000-line
lockfile change buries the five-line fix after it, and there is no side-by-side view for a rewrite. Below the `lg`
breakpoint the changed-file outline is a closed box headed "Files changed 3" above the diffs; reviewers in wave 11 did
not read it as a way to jump, and once they scrolled past it it was gone.

## Solution

1. **Jump to a changed file at narrow widths** (ticket 01). Below `lg`, the outline's summary reads "Jump to a changed
   file" with the count and, once the reader has scrolled into the diffs, the current file's path. The closed outline
   sticks to the top of the viewport while the diffs scroll; open, its list scrolls inside a panel capped at 60 % of the
   viewport, and choosing a file closes it and jumps. From `lg` up the sticky column is unchanged.
2. **Per-file collapse** (ticket 02). Each file card's header is a disclosure: caret, path and `+n −n`. A file with
   more than 400 changed lines (added + deleted) renders collapsed, its header saying "Large diff · 1,204 lines".
   The toolbar above the diffs has Collapse all / Expand all. Jumping to a collapsed file from the outline or a
   `#diff-N` link expands it.
3. **Unified / split toggle** (ticket 03). The toolbar's Unified | Split group, as on the Files tab, switches every
   file. Split pairs deleted and added lines side by side; an added or deleted file stays one column. Below `md` the
   group is hidden and the diff is unified, as on the Files tab.
4. **Viewed** (ticket 04). Each file header has a Viewed checkbox; ticking it collapses the file and dims its outline
   entry, and the toolbar counts `2 / 7 viewed`.

## Decisions (settled by default on 2026-12-18; reopen any that is wrong)

- **Collapse is a native `<details>`.** The card becomes `<details class="diff-file">` with the header as `<summary>`,
  so collapse, and expanding a large file, work without JavaScript; the PR page's button-and-script collapse does not.
  A collapsed-by-default file is `<details>` without `open`. `fragments.FileDiff` keeps its signature for the edit and
  edit-preview pages (never collapsible); the commit page calls a new `fragments.CommitFileDiff`.
- **Threshold 400 changed lines**, a named constant in `internal/view` (`LargeDiffLines`), so the handler-free decision
  is testable. Binary and empty diffs never collapse. No file-count rule: a commit of 300 small files stays expanded;
  the outline is the way through it.
- **Both layouts are rendered on the server**, as on the Files tab, and CSS shows one (`#diff-root[data-view]`, reusing
  the Files tab's rules). This doubles the diff HTML; accepted, because the toggle is instant and works offline from
  the page, and the commit page already caps highlighting at 4 MiB. A file collapsed by default renders its tables too,
  so expanding it needs no request.
- **Split rows come from one function.** `prSplitRows` and its types move to `components` (`DiffSplitRows`,
  `DiffSplitTable`) and the Files tab calls them; the commit page has no comment buttons or expanders, so its split
  table is the plain one.
- **The layout choice is remembered per browser** in `localStorage` (`cz:diff-view`), shared by commits and the Files
  tab, and applied by a script before the first diff paints. Without JavaScript, or with storage blocked, the page is
  unified.
- **Viewed lives in the browser, not the database.** A commit never changes, so the Files tab's "changed since you
  viewed" state has nothing to track, and storing ticks server-side for every commit a person opens would grow a table
  with no reader but them. `localStorage` key `cz:commit-viewed:<full sha>`, a JSON array of display paths, wrapped in
  try/catch; the checkbox is hidden without JavaScript (it would do nothing). Anonymous readers get it too.
- **No whitespace or wrap toggles, no single-file mode** on commits for now: the audit asked for collapse, split and
  viewed. Each can come later from the Files tab's code.
- **Sticky outline only with JavaScript.** Without it the outline renders open above the diffs and does not stick, so
  an open list never covers the diff (`data-js` set by `file-outline.js` gates `max-lg:sticky`).

## Out of scope

The PR Files tab's behaviour (it only switches to the shared split function), the compare page, review comments on
commits, server-side viewed state.

## Mock

`mockups/commit.html`: toolbar, collapsible headers, a large file collapsed by default, Viewed, and the narrow outline.
Mock-only states: `#view=split`, `#files=many`, `#menu=open`, `#viewed=1` (two files ticked).
