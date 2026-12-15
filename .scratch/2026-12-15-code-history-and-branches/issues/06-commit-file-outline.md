# 06: Changed-file outline on the commit page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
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

- [ ] Every changed file has one outline entry with the right status, counts and anchor, including a pure rename and a
      mode-only change
- [ ] The links jump to the diff with the sticky header not covering it; keyboard order is outline, then diffs
- [ ] A commit with one file still shows the outline; a commit with none (empty commit) shows none and no empty column
- [ ] A 60-file commit shows the filter field and it narrows entries
- [ ] Layout holds at 1440 and at a phone width (outline collapsed)
- [ ] Real page checked at 1440 in light and dark with the mock beside it
