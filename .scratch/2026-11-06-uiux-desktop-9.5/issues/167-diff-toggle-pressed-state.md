# Diff toggles: pressed state is a faint grey shift

Created: 2026-12-19
Category: bug
Status: done

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 51 and Claude shard 6 finding 7 (`w12-commit-split`, `w12-pull-files-wrap`, `pull-files-expanders`).

## Problem

Unified/Split, Wrap lines and Expand all mark their pressed state with a small background change that is hard to see, especially in dark, and differs between widths.

## Scope

- One pressed style for every diff toggle: stronger fill plus a check or inset outline, the same at every width

## Acceptance criteria

- [x] Pressed and unpressed are distinguishable at 3:1 in both themes
- [x] `aria-pressed` matches; mock and real match

## Comments

Claude, 2026-12-19: `components.DiffTogglePressed` is the one pressed style (15% foreground fill plus a 1px foreground
inset ring), driven by `aria-pressed:` variants, so the scripts only flip `aria-pressed`. It covers Unified/Split on
commits and pull requests, Hide whitespace, Wrap lines, Single file and the List/Tree file layout. Measured on the real
pages and mocks: the ring is 19.1–19.9:1 against the unpressed toggle's background in light and 16.0–17.9:1 in dark, the
same at every width. Collapse all / Expand all is a one-shot action, not a toggle, so it keeps the plain button style.
