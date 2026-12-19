# Phone and tablet layouts for forms, code, diffs and boards

Created: 2026-12-18
Category: enhancement
Status: done

Parent: Feature gaps item 1 and the phone findings "for the next wave" in the
[wave 11 re-score](../2026-11-06-uiux-desktop-9.5/audit.md#wave-11-re-score-2026-12-18). Docs to read first:
[htmx-patterns](../../docs/htmx-patterns.md), [mockups](../../mockups/README.md), the CSS section of
[CLAUDE.md](../../CLAUDE.md#css).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/phone-layouts` | this T3 worktree | `feat(ui): phone and tablet layouts for forms, code, diffs and boards` |

One PR, one commit per ticket. Each layout is mocked in `mockups/` before its templ changes, in the same commit.

## Problem Statement

At 390 and 820 the re-score found layouts built for a desktop column and squeezed:

- **Issue and pull request forms and detail pages** stack the sidebar (assignees, labels, milestone) after the
  composer and its Submit button, so on a phone a new issue is submitted before its labels are seen, and an existing
  one's metadata sits below the whole timeline.
- **The file tree is gone below `md`** with nothing in its place, and the **blob toolbar** clips Edit and Delete off
  the card at 390.
- **Diff and log lines clip** at 390: `DiffHunkTable`, the pull request Files view and the Actions log viewer keep
  `white-space: pre` in a card that scrolls sideways with no sign it does.
- **The project board** shows one column and a sliver of the next, with no way to pick a stage.
- **The contribution heatmap** (profile and dashboard) squeezes 53 weeks into 340px: cells are slivers and the month
  labels collide.
- **The compare form at 820** wraps the base repository across its read-only field.

## Solution

1. **Metadata first, compact.** Below `lg`, the sidebar is ordered before the form's composer (new issue, new pull
   request) and before the description and timeline (issue and pull request detail), with tighter spacing and, from
   `sm`, two columns. At `lg` and up nothing moves. CSS order only: the timeline and composer markup is untouched.
2. **Files disclosure and a blob overflow menu.** Below `md`, a "Files" button in the tree and blob header opens the
   existing file-tree sidebar inline above the content. Below `sm`, the blob toolbar keeps Raw and Copy and moves
   Blame, Edit and Delete into a "More actions" menu.
3. **Wrap by default on phones.** Below `sm`, diff code cells and log lines wrap (`pre-wrap`, `overflow-wrap:
   anywhere`). On the pull request Files view, the stored Wrap lines choice still wins; with none stored, a phone
   starts wrapped.
4. **Board stage picker.** Below `sm`, the board shows one column at a time at full width, with a stage selector (a
   segmented strip of column names and card counts) above it. The selector is a `data-scroll-strip`.
5. **Heatmap at natural size.** Below `sm`, the heatmap keeps fixed-size cells (as at desktop) in a sideways-scrolling
   strip that starts at the most recent week and fades the edge that can scroll.
6. **Compare form in two rows.** Below `lg`, base repository and branch share one row and head repository and branch
   the next; the read-only base repository truncates with its full name in `title`.

## Decisions (settled by default on 2026-12-18; reopen any that is wrong)

- **Breakpoints.** Sidebar order and the compare form switch at `lg` (where the two-column grids start); the Files
  disclosure at `md` (where the sidebar appears); wrap, the blob menu, the board picker and the heatmap strip at `sm`.
- **CSS order, not moved markup**, for the sidebar: the PR conversation timeline is being edited on another branch
  (`feat/pr-review-threads-timeline`), so markup there stays where it is.
- **Diff scope.** Wrapping and narrow-width behaviour only (`components/diff_table.templ`, `pr_files.templ`'s wrap
  default, CSS). No per-file collapse or split view on commits: `feat/commit-diff-navigation` owns that.
- **Board picker needs JavaScript**, as the board itself does (Alpine). Without it the columns scroll sideways as today.
- **Desktop 1440 is unchanged.** Every ticket proves it with before/after screenshots at 1440, light and dark.
- **Out of scope**: wiki and discussion forms, the blame page (#144), split diff on phones.

## Tickets

1. [Metadata before the composer below lg](issues/01-metadata-before-composer.md)
2. [Files disclosure and blob overflow menu](issues/02-files-disclosure-and-blob-menu.md)
3. [Wrap diff and log lines on phones](issues/03-wrap-diff-and-log-lines.md)
4. [Board stage picker on phones](issues/04-board-stage-picker.md)
5. [Heatmap at natural size on phones](issues/05-heatmap-on-phones.md)
6. [Compare form in two rows at tablet width](issues/06-compare-form-rows.md)

## Verification (every ticket)

Throwaway server on a scratch database seeded with `cz-admin seed --users 12 --orgs 2 --repos 10`; mock and real page
at 1440, 820 and 390 in light and dark; a 1440 before/after pair per touched page showing no change; no horizontal page
scroll (`documentElement.scrollWidth == clientWidth`) at 390.

## Comments

Claude, 2026-12-19: all six tickets are done; the wave 14 re-score of the UI (`../2026-11-06-uiux-desktop-9.5/audit.md`)
measured them at 820 and 390.
