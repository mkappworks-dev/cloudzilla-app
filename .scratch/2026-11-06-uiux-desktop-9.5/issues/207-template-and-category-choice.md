# Template cards, the applied template and the discussion category look unselected

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 54; Claude shard 2 (finding 29) and shard 6 (23 and 24). States `w11-issue-template-chooser`, `w11-issue-template-form`, `new-discussion`.

## Problem

Template cards are flat boxes with no arrow or button. On the form, Bug report and Feature request look the same although the bug template is applied. The selected discussion category is marked only by a faint fill and a small tick, barely visible in dark.

## Scope

- Template cards read as links (arrow or button)
- The applied template and the chosen category have a clear selected style with a ring or check, not fill alone

## Acceptance criteria

- [ ] The selected template and category are identifiable in both themes
- [ ] Mock and real match in both themes
