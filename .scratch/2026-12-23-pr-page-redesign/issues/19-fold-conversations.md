# Fold conversations on the diff and step through them

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 14

Spec: [../spec.md](../spec.md).

## What to build

Conversations no longer have to push the code apart. Fold one or all, and a solid button with an icon and count takes
the place of the line number. Clicking it opens the conversation as a card beside the line, and the code never moves.

## Scope

- A round marker beside the line number folds a conversation. Fold comments does all of them, and is remembered per
  browser.
- The button is solid while unresolved, outlined with a tick once resolved.
- The card opens beside its line from `lg` up and as a bottom sheet below. It stays inside the diff and never covers
  the line. Escape, a click elsewhere or resolving closes it and keeps a reply draft. “Show in diff” puts it back.
- “N unresolved” is a button that goes to the next one. With two or more, arrows step both ways and it reads “2 of 5
  unresolved”. With comments folded, stepping opens the card.
- The card moves the existing thread row rather than copying it, as `static/diff-threads.js` does between layouts, so
  ids stay unique and a draft survives.
- Unfolded conversations keep a readable width instead of the full diff.

## Acceptance criteria

- [ ] Works in Unified and Split, with Single file on and off, and after switching between them with a card open
- [ ] Stepping crosses files in Single file view
- [ ] A linked thread opens the card when comments are folded
- [ ] The marker's accessible name gives the count, the state and the line
