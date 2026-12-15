# Gist pages show a raw hex id, and fork shows no source

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Content +0.05, IA +0.05 |

## Problem

`gist` and `edit-gist` breadcrumb the 32-character uppercase hex id; `edit-gist` makes Public the default radio while Private is listed first (Claude, twice). Gist filename fields look like static headers, so renaming a file or typing `.md` isn't discoverable (Codex). `fork` shows no source repository (the breadcrumb shows only the user) and "Visibility: Public" as plain text.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- Breadcrumb the gist description or first filename; keep the id in the page's secondary line.
- Give the filename an input border and a persistent label.
- Fork names the source repository at the top; the fixed visibility reads as a value (a badge).

## Files

`gist_detail.templ`, `gist_edit.templ`, `gist_new.templ`, `repo_fork.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
