# Merge box: "optional" update on a conflict, no row for passing checks

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 22 and 23; Claude shard 3 (5), shard 7 (33) and
shard 8 (5 and 6). States `pull-conflicts`, `pull-draft-conflicts`, `w15-pull-with-run`, `w15-pull-checks-run`.

## Problem

The behind line always ends "Updating the branch is optional" (`internal/view/components/mergeability_box.templ`), also
directly above a conflict that only merging the base resolves. The box has a row for required checks and one for no
checks, so checks that ran but are not required get no row. The green tick beside the title of a blocked draft has no
visible scope, and "Draft" shows three times. At 390 the Checks banner splits into three narrow columns.

## Scope

- With conflicts, the behind line does not call the update optional
- A row states the result of checks that ran but are not required, linked to the Checks tab
- The title tick says what passed ("CI passed") or moves into the Checks tab
- The Checks banner stacks at 390

## Acceptance criteria

- [ ] No conflicting pull request says the update is optional
- [ ] A pull request with passing, non-required checks shows a checks row
- [ ] Mock and real match in both themes
