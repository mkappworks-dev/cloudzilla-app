# Mock the Overview and the merge box

Created: 2026-12-23
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `mockups/pr.html`: the Conversation tab becomes Overview and the main column is reordered as the spec says, in every
  `#pr=` and `#merge=` state. Activity has its All / Comments / History switch and its order menu, and the comment box sits under the merge box.
- The merge box in `#merge=stack|stack-blocked|stack-behind|stack-restack` is one card with the Stack and Requirements
  sections; a box outside a Stack has neither label. Met requirements fold in every state.
- `mockups/pr_files.html`, `pr_commits.html`, `pr_checks.html`: the tab reads Overview.
- `mockups/COVERAGE.md`, `mockups/index.html`: the new states and the removed "Jump to merge box".

## Acceptance criteria

- [x] The mocks draw the new layout and the sectioned stack box with token classes only
- [x] Checked at 1440, 820 and 390 in light and dark under `make mockups`
- [x] `npx prettier --check "**/*.{md,json,yml,yaml}"` passes

## Comments

**Claude, 2026-12-23.** The user found one long Overview cluttered, so the comment box, unresolved conversations and Activity moved to a Conversation tab (`pr.html#tab=conversation`), and the conflict commands fold.
