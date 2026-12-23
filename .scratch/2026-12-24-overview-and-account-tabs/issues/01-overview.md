# Overview shows what is waiting

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: none

Spec: [../spec.md](../spec.md).

## What to build

Overview matches `mockups/home.html`, signed in, signed out and for a new account.

## Acceptance criteria

- [ ] Four tabs with counts: To review, Your pull requests, Assigned issues, Mentions; four rows at most, with a link to the full list
- [ ] Branches without a pull request, by the rule in the spec; hidden when there are none
- [ ] A branch in a repository the viewer can no longer read is never listed
- [ ] Recent repositories (5) and Activity (7) beside the main column
- [ ] A signed-out visitor sees public repositories and no personal section
- [ ] A new account sees the first steps
- [ ] A failed query shows a warning, not a false zero
- [ ] Matches its mock in light and dark at 1440, 820 and 390
