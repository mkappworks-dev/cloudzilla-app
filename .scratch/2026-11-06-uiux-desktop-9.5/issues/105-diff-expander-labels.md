# Diff expanders are bare chevrons, and the hunk header goes stale

Created: 2026-12-14
Category: enhancement
Status: ready-for-agent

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

- [ ] Every expander shows its action in text at rest, in unified and split layouts
- [ ] No hunk header contradicts the lines shown below it after an expansion
- [ ] Focus behaviour from ticket 98 unchanged (keyboard check in both layouts)
- [ ] `pr_files.html` in `mockups/` matches, checked at 1440 in light and dark

## Verification

`/siteadmin/sturdy-vault/pulls/6/files` on the wave 9 throwaway data (a 120-line file with edits at lines 10 and 70):
both layouts, both themes, before and after each expander.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.
