# Line ranges and copy link

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

- Clicking a line number selects it; Shift+click extends to a range. The hash becomes `#L10` or `#L10-L25`
  (`history.replaceState`, so Back is not flooded). The range gets the highlight of the mock state "Line range"
  (`bg-ring/15` plus an inset 2px `ring` rule on the left); today's `target:` styling is replaced.
- A "Copy link to lines 10–25" button sits on the first selected row, sticky at the right edge, using the Clipboard API
  and falling back to selecting the URL. It confirms with a polite `role=status` text.
- Loading the page with `#L10-L25` opens the Step, highlights the range and scrolls to its first line; a reversed
  range is normalised; a range across Steps highlights both and opens both.
- Works on a window loaded by ticket 01 (the line is requested first, then selected).

## Acceptance criteria

- [ ] Click, Shift+click, and loading a range URL give the same highlight
- [ ] The copied URL, pasted into a new tab, reproduces the selection (live check)
- [ ] Keyboard: the line-number links stay focusable and Enter selects
- [ ] Both themes at 1440; the highlight is distinguishable from the error-row tint
