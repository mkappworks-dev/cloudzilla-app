# Phone footer and a shorter conflict list

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md).

## What to build

The merge box footer reads as one column of buttons on a phone, and a conflict shows a few files instead of ten.

## Acceptance criteria

- [ ] Below 640px every footer button is full width, in one column, in every state
- [ ] The auto-merge strategy is hidden there but still in the button's accessible name
- [ ] More than four conflicting files show three and "Show N more files", which opens the rest
- [ ] Checked against the mock at 1440, 820 and 390 in light and dark
