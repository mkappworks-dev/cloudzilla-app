# Search UI

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 04

Spec: [../spec.md](../spec.md)

## What to build

Replace the DOM-only search in `cmd/server/frontend/static/actions_run.js` with the server search.

- Typing (debounced 250 ms) calls the HTML search route; the bar shows `n of m` (`m` is the total, `1,000+` when
  capped), previous and next buttons (Enter and Shift+Enter in the box too), and a match-case toggle (`aria-pressed`).
- Matches on the page are marked as today. Next or previous to a line not in the DOM loads its window through ticket
  01's route, opens its Step, scrolls and marks it. The mock state "Search "panic"" shows the note for matches past
  the loaded window.
- Clearing the box clears the marks and the count. Escape in the box clears it.
- While a Job is live, new tail rows are marked when they match the active query; the total is refreshed on the next
  input only (spec, out of scope).
- Layout in the log bar of ticket 06; if 06 has not landed, in the existing header position.

## Acceptance criteria

- [ ] A hit on line 9,204 of a 41,230-line log is found, counted, loaded and scrolled to
- [ ] "No matches" shows only when the server says zero
- [ ] Previous/next wrap around; the count and the current mark agree
- [ ] Keyboard-only use works; the count is a `role=status` region
- [ ] Checked in light and dark at 1440 with the mark colour legible on error rows
