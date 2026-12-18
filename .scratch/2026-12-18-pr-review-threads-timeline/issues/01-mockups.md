# Mock the three layouts

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `mockups/pr.html`: the "Unresolved conversations" timeline entry at the end of `#pr-timeline` (open only), with two
  threads, one Outdated, Resolve shown for writers and authors only (`viewer=`); the Ready merge box with notes in its
  neutral header.
- `mockups/pulls.html` and `mockups/my_pulls.html`: a row with the Conflicts pill and rows with "N unresolved".

## Acceptance criteria

- [x] The three mocks draw the new states with token classes only
- [x] Checked at 1440, 820 and 390 in light and dark under `make mockups`
- [x] `npx prettier --check "**/*.{md,json,yml,yaml}"` passes (the mocks are HTML, which the repo does not format)

## Comments

**Claude, 2026-12-18.** The list markers sit in the status cluster, not beside the title: a red pill there reads as the
Closed state badge. At 390px the cluster ran off the row once it held five items, so it now wraps (`pulls.html`,
`my_pulls.html`, and `search.html`, which draws the same row). The timeline rows put the author and reply count under
the excerpt below `sm`, or the excerpt shrank to a few letters.
