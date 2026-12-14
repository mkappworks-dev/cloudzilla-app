# Diff expanders are bare chevrons, and the hunk header goes stale

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-pr-compare-and-diff` | `.worktrees/fix+wave-9-pr-compare-and-diff` | — | polish (wave 9 findings) | S | A11y +0.05, Interaction +0.1 |

## Problem

The expander rows from #389 show only a small chevron in the line-number gutter (`pull-files-expanders`,
`pull-files-expanders-crop`). "Show 6 hidden lines" and "Show 20 more lines above" exist only as `aria-label`s, so a
sighted user sees an unlabelled icon and can't tell a one-step reveal from a 20-line step. The mock in `COVERAGE.md`
describes the rows by those words. After "Show 20 more lines above", lines 47–66 appear but the row above still reads
`@@ -67,7 +67,7 @@` (`pull-files-expanded-viewport`).

## Scope

- Give each expander row visible text beside the chevron ("6 hidden lines", "20 more lines"), in the row's code column
  where the hunk header sits, as the mock describes. Keep the `aria-label`s.
- After an expansion, drop or update the hunk header so it doesn't name a start line above lines now on screen.

## Acceptance criteria

- [x] Every expander shows its action in text at rest, in unified and split layouts
- [x] No hunk header contradicts the lines shown below it after an expansion
- [x] Focus behaviour from ticket 98 unchanged (keyboard check in both layouts)
- [x] `pr_files.html` in `mockups/` matches, checked at 1440 in light and dark

## Verification

`/siteadmin/sturdy-vault/pulls/6/files` on the wave 9 throwaway data (a 120-line file with edits at lines 10 and 70):
both layouts, both themes, before and after each expander.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.

2026-12-14 (Claude, fixed): each expander row is now one cell holding a button per action: the chevron in a
gutter-wide box, then "6 hidden lines" or "20 more lines" in text (the `aria-label`s stay), with the hunk header after
the last button. A click on "above" leaves a row that no longer touches its hunk, so the handler marks it `detached`
(carried in the URL as `detached=1`) and the row omits the header; a click on "below" keeps it. Keyboard check on a
120-line file edited at lines 10 and 70, unified and split, light and dark: focus stays on the same button through
"above" twice and lands on the first revealed row after the last step. That check caught a hole in ticket 98's
behaviour: when a partial click left 20 or fewer lines, the lone "Show N hidden lines" button had a different focus key
and focus fell to `<body>`. The remaining row now carries the clicked key (`fdir=` in the URL). `pr_files.html` matches.
