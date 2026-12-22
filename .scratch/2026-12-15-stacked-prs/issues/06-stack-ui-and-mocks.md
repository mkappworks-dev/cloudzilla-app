# 06: Stack UI on pull request pages and the list

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (UI U1–U5)

## What to build

- U1: the Stack sidebar section (option A) first in the Conversation tab's aside; the chain strip (option B) under the
  title on Files, Commits and Checks.
- U2: merge box "Ready to merge N pull requests" with numbered members and the note about the members above, the
  "Squash and merge N" label, and the "pull request below can't merge" state.
- U3: out-of-date row with a Restack button (`POST …/restack`; `422` swaps in the Needs restack row, `409` re-renders
  the box), and the Needs restack row with its reason and `cz stack sync`.
- U4: the "2/3" chip (option A) in the pull request list, its title the whole chain.
- Mocks: fold these into `pr.html` (as `data-when` states), `pr_files.html`, `pr_commits.html`, `pr_checks.html`,
  `pulls.html`; update `COVERAGE.md` and `index.html`; delete `pr_stack_options.html`.

## Acceptance criteria

- [ ] Each element renders for a stacked pull request and is absent for an unstacked one (templ tests)
- [ ] Restack button: success, `409` and `422` each swap the merge box correctly (handler tests with HX-Request)
- [ ] Router page checks for all four tabs with a stacked pull request
- [ ] Mock and real pages checked at 1440, light and dark
