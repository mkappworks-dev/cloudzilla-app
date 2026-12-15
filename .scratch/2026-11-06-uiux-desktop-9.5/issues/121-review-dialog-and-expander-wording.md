# Review dialog shows its error before any mistake, and expander wording differs

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-pull-requests` | `.worktrees/fix+wave-10-pull-requests` | — | polish (wave 10 findings) | S | Content +0.05, A11y +0.05 |

## Problem

`review-dialog-open`, `pull-files-review-menu`: "A comment needs a summary." is visible, in grey, before the reviewer has typed or submitted anything, so it reads as a pre-error (Claude twice, Codex). In `pull-files-expanders` the first expander says "6 hidden lines" and the others "20 more lines", and two consecutive "20 more lines" rows (down and up chevrons) differ only by chevron direction (Claude, Codex).

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Show the summary hint only for Comment (where it is required) and as an error after a rejected submit; for Approve and Request changes show nothing.
- Name the direction in the expander text ("20 more lines above", "20 more lines below", "6 hidden lines"), keeping the `aria-label`s.

## Files

`internal/view/components/review_dialog.templ`, `internal/view/fragments/diff_expand.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (Claude): done. The dialog hint is a grey note for Comment alone; Approve shows none and Request changes shows its hint only after an empty submit, which turns it red until the reviewer types or switches type. Expander rows read "20 more lines above", "20 more lines below" and "6 hidden lines", with the `aria-label`s unchanged. Both mock pages (`pr.html`, `pr_files.html`) follow. Checked in light and dark at 1440.
