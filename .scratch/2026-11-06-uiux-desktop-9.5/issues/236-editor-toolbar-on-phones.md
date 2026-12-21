# Markdown toolbar is cut at 390 with no way to the rest

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 68; Claude shard 1 (13), shard 3 (22), shard 4
(21) and shard 6 (35). States `issue`, `discussion`, `new-issue`, `new-milestone`, `issue-edit-open`, `issue-new-error`
at 390.

## Problem

In the narrow cards the toolbar shows bold, italic, code and link; quote, lists, tasks and undo are cut with no cue. The
help still suggests dropping files, which a phone cannot do.

## Scope

- A More menu for the tools that do not fit
- An attachment button where attachments are supported

## Acceptance criteria

- [x] At 390 every tool is reachable from a visible control
- [x] Mock and real match in both themes

## Comments

The toolbar follows the width of its own editor, so it also folds in a narrow card on a wide screen. Attach images shows
where the server takes them: repository pages except the wiki, for signed-in readers. The help says "drop or attach
images". The release edit form has its own four-button toolbar, which fits at 390 and stays as it is.
