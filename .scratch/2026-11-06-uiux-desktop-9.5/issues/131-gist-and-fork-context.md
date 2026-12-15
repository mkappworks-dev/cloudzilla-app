# Gist pages show a raw hex id, and fork shows no source

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Content +0.05, IA +0.05 |

## Problem

`gist` and `edit-gist` breadcrumb the 32-character uppercase hex id; `edit-gist` makes Public the default radio while Private is listed first (Claude, twice). Gist filename fields look like static headers, so renaming a file or typing `.md` isn't discoverable (Codex). `fork` shows no source repository (the breadcrumb shows only the user) and "Visibility: Public" as plain text.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Breadcrumb the gist description or first filename; keep the id in the page's secondary line.
- Give the filename an input border and a persistent label.
- Fork names the source repository at the top; the fixed visibility reads as a value (a badge).

## Files

`gist_detail.templ`, `gist_edit.templ`, `gist_new.templ`, `repo_fork.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): gist and edit-gist breadcrumb the description (else the first filename) and keep the id on a secondary line; the filename is a labelled, bordered input on new, edit and added rows through one `GistFilenameHeader`; the fork page breadcrumbs the source repository and shows the fixed visibility as a badge. The edit-gist radio order was left alone: the checked option follows the gist's stored visibility. Checked on a seeded throwaway server at 1440 in light and dark.
