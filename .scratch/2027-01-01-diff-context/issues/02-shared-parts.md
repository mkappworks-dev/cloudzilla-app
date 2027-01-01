# 02: Move the Files tab's parts into shared components

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

- The file panel, View menu, file card and both tables leave `pages/pr_files.templ` and `pr_files_toolbar.templ` for shared components with their own view-model. Slots hold what only a pull request has.
- `static/pull-files.js` splits into the shared controls and the pull request's own.
- "Collapse all" joins the View menu.

## Acceptance criteria

- [ ] The Files tab's HTML is the same before and after on one seeded pull request, except for "Collapse all"
- [ ] Threads, folding, line ranges, Single file and the since-review views still work in a browser
