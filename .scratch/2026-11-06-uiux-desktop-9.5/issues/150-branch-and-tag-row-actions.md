# Branch and tag rows: a bare "commits" word and a red Delete on every row

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score", the list for the next wave): `refs` branches and tags.

## Problem

Each row ends in a lowercase "commits" in muted text that does not look like a link, and a full-strength red outline
Delete, so a list of ten branches carries ten red buttons that outweigh the branch names.

## Scope

- "commits" becomes a History link with an icon and an `aria-label` naming the ref.
- Delete becomes the destructive-ghost icon button: muted until hover or focus, red then, with the same confirm,
  `aria-label` and title. Branches and tags keep one pattern (ticket 137).
- `mockups/refs.html` matches.

## Acceptance criteria

- [x] The history link reads as a link on both lists
- [x] Delete is muted at rest and red on hover and focus, the same on branches and tags
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Done. `refHistoryLink` (a history icon and "History", `aria-label` "Commit history of X") on
both lists; Delete is `ButtonDestructiveGhost` at icon size with the ref in `aria-label` and `title`, the same as the
project row delete, and the default branch keeps a `w-8` placeholder so the columns line up. Checked on the throwaway
server (as the repository owner) and `mockups/refs.html` at 1440, 820 and 390 in both themes.
