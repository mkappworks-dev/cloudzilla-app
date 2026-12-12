# 23: Autocomplete @mentions and #references in editors

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- No mention or suggest wiring in `markdown_editor.templ` or the editor script (`layout.templ:380-425`)
- `GET /search/palette?mode=@` and `mode=#` already return users and issues filtered by `readableBy`

## User impact

People have to remember exact usernames and numbers, and a mistyped mention silently notifies no one.

## What to build

- [x] Caret-anchored listbox on `@` and `#` backed by the palette endpoints, keyboard-operable with the combobox ARIA pattern
- [ ] ~~Team mentions included once teams resolve in pickers (see the team-reviewers ticket)~~ (waits on ticket 37)

## Comments

2026-12-11 (Claude): `static/markdown-suggest.js` opens a caret-anchored listbox after `@` (two characters, users only)
and `#` (the repository's latest open issues and PRs, or a number or words), from `/search/palette?format=json`. The
textarea is the combobox: arrows move, Enter or Tab inserts, Esc closes without closing a dialog. Team mentions wait on
ticket 37 (teams in pickers), so that box is struck rather than built.
