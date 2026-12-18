# With JavaScript off every page renders dark

Created: 2026-12-18
Category: bug
Status: ready-for-agent

From the wave 11 re-score (audit.md, "Wave 11 re-score", the list for the next wave): the three no-JavaScript states.

## Problem

`layout.templ` renders `<html class="dark">` and a head script swaps it for `light` when the saved or system theme is
light. Without JavaScript the class stays, so every page is dark whatever the system theme.

## Scope

- The server renders no theme class; the head bootstrap adds `dark` or `light` before paint, so with JavaScript the
  result is unchanged.
- With no class, the theme follows `prefers-color-scheme`: the dark tokens, the `dark:` variant and the generated code
  themes also apply under `@media (prefers-color-scheme: dark)` when `<html>` has neither class.
- The theme toggle is hidden without JavaScript, as it cannot work.

## Acceptance criteria

- [ ] JavaScript off, system light: pages, code and Markdown render light
- [ ] JavaScript off, system dark: pages render dark as before
- [ ] JavaScript on: saved and system themes look as before
- [ ] Mock shell keeps the same polarity

## Comments

2026-12-18 (triage): ready-for-agent.
