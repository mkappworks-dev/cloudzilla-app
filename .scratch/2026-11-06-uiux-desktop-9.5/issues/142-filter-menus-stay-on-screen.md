# Filter menus stay on screen

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 2 and a Claude shard
(`w11-repo-pulls-checks-menu` at 820).

## Problem

A filter menu's panel (`ListFilterBar`, the history filter, the project board filter) hangs from the right edge of its
trigger. At 820 the repository pull request bar wraps, Checks lands at the left edge, and its panel opens off the left
side of the screen with only a sliver showing.

## Scope

- `static/popover-fit.js`, loaded by the layout: when a `<details>` opens, its `.absolute.top-full` panel hangs from the
  left edge of the trigger if the right-hung panel would leave the screen, and from the right edge if the reverse.
- The mocks load the same script through `shell.js` and `mockups/server.js`.

## Acceptance criteria

- [x] At 820 the Checks menu on a repository's pull requests opens fully on screen, in both themes
- [x] Menus that already fit (Sort at 1440, every menu at 1440) keep their position
- [x] Mock and real match

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** On the throwaway server at 820 the Checks panel went from a sliver off the left edge to its
three options and note under the trigger; Sort at 1440 still hangs from its right edge. The 1440 pages otherwise differ
from origin/main only in the footer's build label.
