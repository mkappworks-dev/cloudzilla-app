# The Code page starts at the files

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md). Mocks: `repo.html`, `repo.html?fork=1`, `repo.html?state=empty`.

## What to build

In `repo.templ`, remove the title row, box the sidebar in the order the spec gives, and draw Watch, Star and Fork once as a single row. `fragments/watch_button.templ` and `fragments/star_button.templ` replace those buttons after a click, so they change with it.

## Acceptance criteria

- [x] One `h1` with owner and name remains for screen readers
- [x] Description and "Forked from" show in About, and the description also above the summary strip below `lg`
- [x] Watch, Star and Fork sit above About from `lg` and above the files below it, with no element drawn twice
- [x] Toggling Watch or Star keeps the row's look, and "Unwatch" with a four-digit count still fits
- [x] A signed-out visitor still gets the sign-in links, and the star count still opens stargazers
- [x] Archived, mirror, fork and empty repositories render correctly
- [x] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
