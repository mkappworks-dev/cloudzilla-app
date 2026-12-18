# Blame on phones

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 6 (Blame area 6.50) and a Claude shard
(`blame` at 390).

## Problem

The blame commit column is 280px wide at every width. At 390 it takes almost the whole panel, so the code starts at the
right edge and shows two or three characters per line.

## Scope

- `BlameRow` and the blame `<colgroup>`: below `sm` the commit column is 84px and shows the SHA (and signature mark)
  only; author and date return from `sm` up. The code scroller fades its right edge while there is more
  (`data-scroll-strip`, ticket 139).
- `mockups/blame.html` follows.

## Acceptance criteria

- [x] At 390 the code of `.gitignore` and a 9-line Rust file reads from its first character, in both themes
- [x] At 820 and 1440 the commit column is unchanged
- [x] Mock and real match

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** On the throwaway server at 390 `src/session_resolve.rs` went from "use"/"pub" clipped at the
edge to whole lines from the first character; at 1440 both blame pages match origin/main except the footer's build
label.
