# Mock the three layouts

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `mockups/pr.html`: the "Unresolved conversations" timeline entry at the end of `#pr-timeline` (open only), with two
  threads, one Outdated, Resolve shown for writers and authors only (`viewer=`); the Ready merge box with notes in its
  neutral header.
- `mockups/pulls.html` and `mockups/my_pulls.html`: a row with the Conflicts pill and rows with "N unresolved".

## Acceptance criteria

- [ ] The three mocks draw the new states with token classes only
- [ ] Checked at 1440, 820 and 390 in light and dark under `make mockups`
- [ ] `npx prettier --check` passes on touched files
