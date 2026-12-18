# Viewed toggle on commits

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md). Waits for `feat/phone-layouts` (changes the file card header).

## Scope

- A Viewed checkbox in each `CommitFileDiff` header (Files tab label classes), hidden without JavaScript, that does not
  toggle the `<details>` when clicked.
- Ticking collapses the file, dims its path and its outline entry, and updates `n / N viewed` in the toolbar;
  unticking reverses it without expanding.
- State in `localStorage` `cz:commit-viewed:<full sha>` (JSON array of display paths), read and written in try/catch;
  restored on load.
- Docs and the mock.

## Acceptance criteria

- [ ] Ticking a file collapses it, dims its outline entry and counts it; a reload keeps it
- [ ] With storage blocked the checkbox still works for the visit and the page throws nothing
- [ ] Clicking the checkbox never toggles the file by itself
- [ ] Verified on mock and real page at 1440, 820 and 390, light and dark
