# 23: Autocomplete @mentions and #references in editors

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- No mention or suggest wiring in `markdown_editor.templ` or the editor script (`layout.templ:380-425`)
- `GET /search/palette?mode=@` and `mode=#` already return users and issues filtered by `readableBy`

## User impact

People have to remember exact usernames and numbers, and a mistyped mention silently notifies no one.

## What to build

- [ ] Caret-anchored listbox on `@` and `#` backed by the palette endpoints, keyboard-operable with the combobox ARIA pattern
- [ ] Team mentions included once teams resolve in pickers (see the team-reviewers ticket)
