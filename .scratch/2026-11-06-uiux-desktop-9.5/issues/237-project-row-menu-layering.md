# The next project's "…" shows through the open row menu

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 30. States `w14-projects-row-menu`.

## Problem

With the first project's menu open, the second row's "…" is drawn on top, beside "Delete project…" at 390. Each row
wraps its menu in `relative z-10` (`internal/view/pages/projects.templ`), so a later row paints over an earlier row's
menu. One reviewer found it; confirmed in the shots and the code. `milestones.templ` uses the same wrapper.

## Scope

- An open row menu is above every other row, on projects and milestones

## Acceptance criteria

- [ ] With the first row's menu open at 1440, 820 and 390, nothing from the next row shows through
- [ ] Mock and real match in both themes
