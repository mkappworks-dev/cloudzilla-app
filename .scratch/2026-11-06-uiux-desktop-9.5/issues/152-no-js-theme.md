# With JavaScript off every page renders dark

Created: 2026-12-18
Category: bug
Status: done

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

- [x] JavaScript off, system light: pages, code and Markdown render light
- [x] JavaScript off, system dark: pages render dark as before
- [x] JavaScript on: saved and system themes look as before
- [x] Mock shell keeps the same polarity

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Done. `<html>` renders no theme class and the head script adds `dark` or `light`. The `dark`
variant gains a `prefers-color-scheme: dark` branch for an `<html>` with neither class, and the dark tokens and the
`.mention` colour now use `@variant dark`, so they follow it too. `highlight.Stylesheet` scopes light themes to
`html.light` and repeats every rule under `prefers-color-scheme` for the classless case (code-themes.css 70 KB → 149
KB, 9.7 KB gzipped). The theme toggle is `js-only`. The legacy `.dark .bg-gray-*` shim stays class-only: no template
uses those classes. Checked a repository, a blob and an issue with JavaScript off at 1440, 820 and 390 in both system
themes; with JavaScript on the blob and issue pages match origin/main pixel for pixel apart from font antialiasing
noise, which the unchanged mock shows too. Mocks always run `shell.js`, which keeps `dark` or `light` on `<html>`.
