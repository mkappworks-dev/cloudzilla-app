# 06: Changed-file outline on the commit page

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md) (Commit page). Mock: [commit.html](../../../mockups/commit.html) (`#files=many` for the
filter field). Blocked by 05 only because both edit `commit.templ` and `commit.html`; there is no code dependency.

## What to build

- `components.FileOutline(files []service.FileDiff)` and the commit page's layout: at 1440 a sticky left column beside the
  diffs, on narrow screens a collapsed `<details>` above them. Each entry: a status mark (added `+`, modified `●`,
  deleted `−`, renamed `→`, with a text label for screen readers), the path (a rename reads `old → new`, long paths
  truncate from the left with the full path in `title`), `+n −n` (or "binary"), and a link to the file's anchor.
- `fragments.FileDiff` gets a stable `id` (`diff-<index>`; check whether the pull request Files tab already uses one and
  match it so a link works on both) and `scroll-margin-top` for the sticky header. The outline marks the entry of the file
  nearest the top as `aria-current="location"`, with a small script that is optional (the links work without it).
- A filter field above 20 files, narrowing entries by path in the browser (the file tree sidebar's behaviour; reuse its
  script if it generalises, otherwise a few lines of Alpine).
- Update `mockups/commit.html`, `mockups/COVERAGE.md` and the commit section of `docs/code-browser.md`.

## Acceptance criteria

- [x] Every changed file has one outline entry with the right status, counts and anchor, including a pure rename and a
      mode-only change
- [x] The links jump to the diff with the sticky header not covering it; keyboard order is outline, then diffs
- [x] A commit with one file still shows the outline; a commit with none (empty commit) shows none and no empty column
- [x] A 60-file commit shows the filter field and it narrows entries
- [x] Layout holds at 1440 and at a phone width (outline collapsed)
- [x] Real page checked at 1440 in light and dark with the mock beside it

## Comments

**Claude, 2026-12-15.** Done. Notes and deviations:

- `fragments.FileDiff(f, id)` takes the anchor; the commit page passes `diff-<index>`, the id the PR Files tab already
  gives its sections, and the edit and preview pages pass `""`. The column is 260 px, the PR Files tab's and the file
  tree sidebar's width (the mock had 17rem and now matches).
- The app has no sticky site header, so the diffs take `scroll-mt-4` (the mock's `scroll-mt-20` came down with it); a
  jump puts the file's header 16 px from the top. A jump to one of the last files, which can't reach the top, still
  marks that entry current.
- The filter is a few lines of Alpine: `file_tree.js`'s `fileTree` filters folders and saved open state, which the flat
  outline doesn't have. It is `x-cloak`ed, so without JavaScript there's no dead field.
- The outline renders open and `file-outline.js` closes it below `lg`, so without JavaScript a phone shows it expanded
  above the diffs; at `lg` the summary can't collapse it.
- `FileDiff` has no mode, so a mode-only change reads as Modified with `+0 −0` (`TestGetCommit_ListsPureRenameAndModeOnlyChange`
  checks `GetCommit` lists it, and a pure rename, as one file each).
- Checked on a throwaway server at 1440 in light and dark beside `commit.html` and `commit.html#files=many`: a six-file
  commit (rename, delete, add, binary, mode-only, modify), a 60-file commit (filter narrows 60 to 3, Escape clears it,
  the current entry follows the scroll), anchor jumps, Tab order (Download, parent, outline, then diffs), a one-file
  commit (outline), an empty commit (no nav, no grid), and 390 px wide (collapsed, opens without horizontal scroll).
