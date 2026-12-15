# Copy buttons confirm with a tick only

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-controls-and-feedback` | `.worktrees/fix+wave-10-controls-and-feedback` | — | polish (wave 10 findings) | S | A11y +0.1, Interaction +0.05 |

## Problem

`repo-commits-copied-viewport`, `pull-conflicts-copied-viewport`: after a press the only change is a small green tick replacing the glyph. It names nothing that was copied and nothing announces it (Claude twice, Codex). Ticket 84 added the tick; the text and the announcement are the missing half.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Show "Copied" beside or under the tick for about two seconds, and add a polite live region with "Copied SHA" or "Copied commands".
- One component for the commit rows, the pull request commit list and the conflict box.

## Files

`internal/view/components/copy_button.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (Claude): done. `CopyButton` and `CopyText` now share `copyFeedback`: a "Copied" pill floats left of the tick for two seconds and a polite live region says "Copied commit SHA" or "Copied commands" (the label with "Copy " turned into "Copied "). `CopyBlock` uses `CopyButton`, so the pull request checkout and conflict boxes get both. `mockups/shell.js` adds the same pill to every mock with a copy button. Checked on a seeded throwaway server in light and dark at 1440: commit list and pull request commit list. The checkout block sits in a closed menu on the pull request page and was not shot; it renders through the same component, which the component tests cover.
