# Code editor for web edits

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/web-code-editor` | `.worktrees/feat+web-code-editor` | — | polish (wave 4 findings) | M | Features +0.2, Interaction +0.1 |

## Problem

Editing and adding a file in the browser uses a plain monospace textarea with no highlighting or line numbers, and
the upload control is an unstyled native file input (wave 4, Claude, `repo-new-file`, `edit-file`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- A self-hosted, lazily loaded code editor with line numbers and syntax highlighting replaces the textarea on the edit
  and new-file pages, falling back to the textarea without JavaScript.
- The file input is styled like the release asset upload.

## Files

- `pages/edit_file.templ`, `pages/new_file.templ`, `cmd/server/frontend/static/`; mocks `edit_file.html`, `new_file.html`;
  needs a spec (`/to-spec`) for the editor choice

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
