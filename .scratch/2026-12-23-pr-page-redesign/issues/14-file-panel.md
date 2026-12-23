# File list and comments panel on Files changed

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 07

Spec: [../spec.md](../spec.md).

## What to build

The panel beside the diff answers three things: what files there are, what I have viewed, and where the comments are.
It works for four files or four hundred.

## Scope

- The panel starts level with the diff controls and holds the viewed count, the line totals and the files; the summary
  line above the diff goes.
- List view, the default, gives each file two lines: change mark, name and comment count, then folder and line counts.
  Folders are small grey monospace ending in “/”. The tree adds filled folder icons and guide lines, and puts a folder
  holding a single folder on one row.
- A viewed file is dimmed with a tick, one changed since it was viewed has a blue dot, a conflict a red triangle. The
  comment icon is dark while something is unresolved and grey after.
- A Comments tab lists every conversation by file with line, state, opening words and replies; a click jumps to it.
- “Find a file” appears past ten files.
- The page opens in Split, Single file and list view, with Previous and Next file under the diff; a stored choice
  still wins. Below `md` it is unified. Below `xl` the options fold into View.
- Outdated conversations stay reachable from the Comments tab.

## Acceptance criteria

- [ ] Usable with 128 files: typing in Find a file has no visible delay
- [ ] Existing links (`#thread-`, a file's anchor) open the right file in Single file view
- [ ] Viewed marks, conflict marks and pending counts keep working in both layouts
- [ ] Merged pull requests and “Diff unavailable after merge.” still render
