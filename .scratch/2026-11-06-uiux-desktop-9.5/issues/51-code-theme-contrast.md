# Code themes readable on their background

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-4` | — | ships with wave 4 | polish (wave 4) | S | Dark +0.1, Accessibility +0.2 |

## Problem

A review of every catalog code theme on a Go file and a diff, at 1440 in its own mode, measured each token colour
against the theme background. 13 of the 15 themes ship colours under WCAG AA's 4.5:1: Solarized Light's keywords
(3.0:1) and comments (2.5:1), Tokyo Night Day's types (1.8:1), Catppuccin Latte's punctuation (1.9:1), Rosé Pine
Dawn's constants (2.1:1), Monokai and Dracula comments (3.0:1), Nord's prompts (1.7:1). Diff rows add a green or red tint
on top, which lowers some further.

## Scope

- Lift any token colour under 4.5:1, against the theme background and against it under each diff tint, by moving its
  lightness only, so hue and saturation, and the theme's character, stay.
- Keep the settings swatches in step with the generated colours.

## Files

- `internal/highlight/contrast.go`, `stylesheet.go`, `themes.go`; `cmd/server/frontend/static/code-themes.css`
- `docs/code-browser.md`

## Acceptance criteria

- [x] Every colour in `code-themes.css` meets 4.5:1 on its background and on diff rows
- [x] Hue is unchanged for every lifted colour
- [x] Mocks pick up the regenerated stylesheet (`mockups/input.css` imports it)

## Comments

2026-12-11 (Claude): shipped. `TestStylesheet_TokensMeetAAOnTheirBackground` parses the generated CSS and checks every
colour; the before/after sheet of all 15 themes was reviewed in light and dark. The diff tints in `diffTints` must follow
`--success` and `--destructive` in `tailwind/input.css`.
