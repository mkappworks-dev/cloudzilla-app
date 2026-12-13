# Code editor for web edits

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Features +0.2, Interaction +0.1 |

## Problem

Editing and adding a file in the browser uses a plain monospace textarea with no highlighting or line numbers, and
the upload control is an unstyled native file input (wave 4, Claude, `repo-new-file`, `edit-file`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- A self-hosted, lazily loaded code editor with line numbers and syntax highlighting replaces the textarea on the edit
  and new-file pages, falling back to the textarea without JavaScript.
- The file input is styled like the release asset upload.

## Files

- `pages/edit_file.templ`, `pages/new_file.templ`, `cmd/server/frontend/static/`; mocks `edit_file.html`, `new_file.html`

## Acceptance criteria

- [x] Each item in Scope done
- [x] CodeMirror 6 vendored as one committed prebuilt bundle with its licence under `cmd/server/frontend/static/vendor/`, loaded through `assets.URL` on the edit and new-file pages only; build recipe in `docs/dev-loop.md`
- [x] Gzipped bundle (core plus the language set) at most 400 KB; the textarea stays as the no-JS fallback and the editor writes back to it on submit
- [x] Keyboard: Escape then Tab leaves the editor; its accessible name is the file path
- [x] ADR 0011 written
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- No spec needed: the choice is made here. The frontend has no JS build (`package.json` holds only Prettier; one
  vendored `alpine.min.js`), so the editor is CodeMirror 6 as one committed, prebuilt, lazily loaded bundle. Monaco is
  about 5 MB with a worker loader; a Chroma-highlighted textarea overlay has brittle cursor sync and a request per
  keystroke.
- Languages load by file extension, plain text by default. The form POST is unchanged.
- ADR 0011 records the lasting rule: vendored prebuilt bundles, no JS build in the repo.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.
