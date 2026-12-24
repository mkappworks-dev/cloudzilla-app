# Overview shows what is waiting

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: none

Spec: [../spec.md](../spec.md).

## What to build

Overview matches `mockups/home.html`, signed in, signed out and for a new account.

## Acceptance criteria

- [x] Four tabs with counts: To review, Your pull requests, Assigned issues, Mentions; four rows at most, with a link to the full list
- [x] Branches without a pull request, by the rule in the spec; hidden when there are none
- [x] A branch in a repository the viewer can no longer read is never listed
- [x] Recent repositories (5) and Activity (7) beside the main column
- [x] A signed-out visitor sees public repositories and no personal section
- [x] A new account sees the first steps
- [x] A failed query shows a warning, not a false zero
- [x] Matches its mock in light and dark at 1440, 820 and 390
