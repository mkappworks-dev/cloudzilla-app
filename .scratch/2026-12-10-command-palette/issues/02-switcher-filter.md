# 02: Filter field in the account/org and repository switchers

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Switcher filter)

**What to build:** a filter field at the top of each topbar switcher once its list holds more than `switcherLimit` entries, filtering the full list in the browser.

**Blocked by:** None (can start immediately).

- [ ] Every entry rendered, those past `switcherLimit` hidden; the rendered list is capped at 500
- [ ] Opening focuses the field; substring match, case-insensitive; up to 8 matches shown
- [ ] ↑/↓ move between field and rows, Enter in the field opens the first match, Esc clears then closes
- [ ] "No repositories match" / "No organizations match"; "View all N matches" carries `?q=` for repositories
- [ ] An org profile's repositories tab filters by `?q=` like a user profile does
- [ ] A list of 8 or fewer has no field
- [ ] The dropdown stays open when the field is clicked
- [ ] Layout test for the field threshold and the hidden overflow; browser check of keys in light and dark
- [ ] `mockups/shell.js` already renders the filter; keep it in step with what ships
