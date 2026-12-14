# Editor pages: gist, wiki, new file and release form

Created: 2026-12-14
Category: enhancement
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): Gist files use `FileEditor`, which hides the Write/Preview tabs and Markdown toolbar unless the
filename is `.md`, `.markdown` or `.mdx`; `file-editor-kind.js` flips it as the name is typed, so rows added with "Add
file" follow too. Visibility moved under the description, and new gists default to Private (the ticket flagged Public as
the surprise; the edit form keeps the gist's current value). Wiki forms share one naming sentence; the edit form now
accepts spaces and turns them into hyphens like the new form, instead of a hard `pattern`. Wiki Delete moved to a "More
page actions" menu and Cancel is an outline button. New file has one tab strip (Create new file, Preview changes, Upload
a file; `#upload` still opens the last) and a new `POST /{owner}/{repo}/new-preview/{ref}` that answers with an
all-additions diff, refusing an empty path, an existing path and contents over 1 MB with a toast. The release tag field
lists the repository's tags and says "Existing tag" or "New tag"; the description editor sits in a bordered, focus-ringed
box. Mock-only states: `new_file.html#preview`, `#upload`.
