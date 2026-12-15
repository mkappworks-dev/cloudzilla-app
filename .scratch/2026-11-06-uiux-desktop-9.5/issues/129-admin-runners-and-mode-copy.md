# Admin Runners and Admin mode copy is raw or ambiguous

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Content +0.1 |

## Problem

`admin-runners`: CI limits are raw keys (`ci.max_job_minutes 360`) with no label or unit, "Claim Jobs" is capitalised mid-sentence, and the page is read-only with no pointer to where to change a limit (Claude, Codex). `admin-mode-page`: "Ends when you leave it" doesn't say whether leaving the page, the section, the tab or the session ends it (Codex).

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Show a label and unit ("Longest job, minutes") with the key as secondary code, and link to the configuration doc for changing it.
- Sentence-case "claim jobs". Add one line: "Jobs stay queued until a runner claims them."
- Admin mode says exactly what ends it and when.

## Files

`admin_runners.templ`, `admin_mode.templ`, `docs/ci.md`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): each CI limit has a label with its unit ("Longest job, minutes") and the key beneath it, and the card links to the configuration reference; the instance runners line is sentence case and says jobs stay queued until a runner claims them; admin mode says it ends after the configured time, or sooner on Leave admin mode, sign-out or a password change. Checked on a seeded throwaway server at 1440 in light and dark.
