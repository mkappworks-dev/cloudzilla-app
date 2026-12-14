# Editor pages: gist, wiki, new file and release form

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/settings-and-editor-polish` | `.worktrees/fix+settings-and-editor-polish` | — | polish (wave 7 findings) | M | Interaction +0.1, Content +0.1 |

## Problem

1. Gist and new-gist show Markdown bold and link tools over a Go file, with visibility radios at the bottom-left beside Cancel; new gist defaults to Public (`edit-gist`, `new-gist`; both).
2. Wiki title help says spaces become hyphens on a new page but limits the title to slug characters on edit; the Delete button is a page-level red outline; Cancel is plain text (`new-wiki-page`, `edit-wiki-page`, `wiki`; both).
3. New file puts upload below a very large editor with no limits and no Preview changes (`new-file`; Codex). The release form's description box has a weak boundary and the tag field doesn't say existing or new (`new-release`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Code editing presentation for source files, Markdown tools only for Markdown; visibility near the top.
- One naming rule for wiki pages, stated the same on both forms; Delete in an overflow menu.
- Create or upload choice first with limits; the same preview pattern as edit; a stronger editor boundary and tag state on releases.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
