# Blockers link to their fix

Created: 2026-12-23
Category: enhancement
Status: done
Blocked by: none

Spec: [../spec.md](../spec.md).

## What to build

A blocker row in the merge box takes you to where it is fixed, and required checks are named instead of only counted.

## Acceptance criteria

- [x] The required checks row links to Checks and names the checks that haven't passed, failing first, five at most
- [x] A name links to its target, or to Checks when it has none; an unsafe target is never rendered as a link
- [x] A required check that never reported is listed as "Not reported yet"
- [x] Blocking unresolved conversations link to the first one
- [x] One unverified commit links to that commit, several link to the Commits tab
- [x] "View checks" is gone from the footer, since the row has the link
