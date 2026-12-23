# Repository menu as a bottom sheet on phones

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## What to build

On a phone, one button names the current repository section and opens a sheet with all of them, their icons and
counts, in place of a row that scrolls sideways.

## Scope

- `repo_subnav.templ`, below `sm`, on every repository page. Wider screens don't change.
- The current section is marked, and rows are at least 44px high.
- Without JavaScript the present scrolling row stays.

## Acceptance criteria

- [ ] The sheet lists exactly the sections the viewer may see, Settings included for a manager only
- [ ] Focus is kept in the sheet and returns to the button
- [ ] `repo_subnav_test.go` covers the button's label on each section
