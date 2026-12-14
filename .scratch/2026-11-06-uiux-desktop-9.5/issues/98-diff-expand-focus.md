# Focus drops to the page after a diff gap expands fully

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/diff-expand-focus` | `.worktrees/fix+diff-expand-focus` | — | polish (wave 8 follow-up) | S | A11y +0.1 |

## Problem

On a pull request's Files tab, an expander row's button swaps the row (`hx-target="closest tr"`, `hx-swap="outerHTML"`)
for the revealed context lines (`fragments.DiffExpansion`). When the click reveals the whole gap ("Show N hidden lines",
or the last 20-line step), the response has no expander row left. `static/focus-restore.js` then finds no element with
the button's `data-focus-key`, the button has no `data-focus-after`, and the swapped rows hold no control, so focus
falls to `<body>`. A keyboard user is sent back to the top of the page. Seen in the live check for #389: after "Show 13
hidden lines", `document.activeElement` was `BODY` in light and dark.

Partial expansions are expected to keep focus, because the rest of the gap's row comes back with a button carrying the
same `data-focus-key` (`DiffExpander.FocusKey`). That path wasn't checked live in #389.

## Scope

- When a click reveals the rest of a gap, move focus to something sensible next to the revealed lines, such as the
  first revealed row, made focusable with `tabindex="-1"`, or the next control in the file. Follow "Focus After a Swap"
  in `docs/htmx-patterns.md` (`data-focus-after`, or a `data-focus-key` on the target) rather than adding a one-off
  script.
- Check that partial expansions (up and down, unified and split) keep focus on the same control.

## Acceptance criteria

- [x] After a full expansion, `document.activeElement` is inside the file's diff, not `<body>`, in unified and split
- [x] After a partial expansion, focus stays on the matching button of the remaining row
- [x] A render or browser test covers the attribute that drives the focus move
- [x] `pr_files.html` mock matches, if its markup changes

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md): expand by keyboard (Tab to
the button, Enter) and read `document.activeElement` after the swap.

## Comments

2026-12-14 (Claude): opened from the #389 follow-up. The PR body listed it under Merge Danger as a known gap.

2026-12-14 (Claude, fixed): The user asked for the fix directly, so it skipped triage. When a click leaves no expander row,
the handler sets `DiffExpansion.FocusKey` to the clicked button's `data-focus-key`, and `fragments.DiffExpansion` puts
it on the first revealed row along with a focus-visible outline. `focus-restore.js` looks that key up first and gives
the row `tabindex="-1"`, so no new script is needed. A keyboard check (Tab, Enter) on a throwaway server: a full
expansion focuses the first revealed row, and a partial step keeps focus on "Show 20 more lines above", in unified and
split, light and dark. The `pr_files.html` mock moves focus the same way.
