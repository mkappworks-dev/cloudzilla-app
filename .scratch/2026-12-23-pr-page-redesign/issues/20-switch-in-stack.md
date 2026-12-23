# Switch between a Stack’s pull requests in place

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 13, 17

Spec: [../spec.md](../spec.md).

## What to build

Choosing another pull request in the Stack card, the Stack menu or the merge box replaces the page's content without a
full load. Back returns to where you were.

## Scope

- Links keep their `href` and add `hx-get`, `hx-target` and `hx-select` on `#main-content`, and `hx-push-url`. The
  current tab is kept.
- The row shows a spinner while loading; the page goes to the top with focus on the title.
- An unsent comment stays with the pull request it was typed on.
- The page title, the visit record and the repository sections follow the new pull request.
- Every tab switches in place; ticket 01 made the scripts safe for it.

## Acceptance criteria

- [ ] Switching ten times leaves the same listeners as one load, on each tab
- [ ] Back and Forward restore the right pull request, and a reload shows the same page
- [ ] A member that was merged or can't be read any more loads its normal page
- [ ] With JavaScript off the links work
