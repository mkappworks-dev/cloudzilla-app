# Composer toolbar on phones

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 7 and two Claude shards (`new-issue`,
`new-pull`, `new-wiki-page`, `issue`, the issue edit states at 390).

## Problem

At 390 the Markdown composer's formatting toolbar ends mid-icon: the quote button is half cut and list, task and undo
sit past the edge with nothing saying the row scrolls. The toolbar had no `min-w-0`, so it overflowed its header
instead of scrolling inside it.

## Scope

- `markdownEditor`: the toolbar is `min-w-0` (it scrolls within the header), its buttons don't shrink, and it carries
  `data-scroll-strip` so the edge with more tools fades (ticket 139).
- Every mock toolbar (`markdown-editor.js` and the 16 static copies) takes the same classes; most had drifted and
  lacked the scroller.

## Acceptance criteria

- [x] At 390 the toolbar scrolls inside the composer and fades its right edge until the last tool, in both themes
- [x] At 1440 the composer is unchanged
- [x] Mock and real match

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Checked the issue page and the issue form at 390 and 1440 on the throwaway server; at 1440 they
match origin/main except the footer's build label.

Left for a later wave: the reviewers also want the sidebar metadata (assignees, labels, milestone) above the submit
button on phones; that is a layout change to every issue and pull request form, not polish.
