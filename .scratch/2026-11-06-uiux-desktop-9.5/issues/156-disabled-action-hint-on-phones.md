# Disabled-action hint squeezed beside the buttons at 390

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 10 and Claude shard 2 finding 3 (`new-organization`, `sso-settings` at 390, both themes).

## Problem

The sentence that explains why Create organization (or an SSO toggle) is disabled sits in the button row, so at 390 it is a column about 60px wide, wrapping over four to nine lines and crossing the card border.

## Scope

- Below `sm` the hint takes its own full-width row above the buttons, tied to them with `aria-describedby`

## Acceptance criteria

- [ ] At 390 the hint reads in at most two lines and stays inside the card on both pages
- [ ] 1440 unchanged; mock and real match in both themes
