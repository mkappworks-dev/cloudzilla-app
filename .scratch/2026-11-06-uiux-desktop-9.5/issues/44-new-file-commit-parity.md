# Add a file matches the edit page

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/new-file-commit-parity` | `.worktrees/feat+new-file-commit-parity` | `feat(repo): add a file to a new branch with a pull request` | polish (wave 3 re-score) | M | Features +0.2, Visual +0.1 |

## Problem

Found by the wave 3 re-score.

1. Editing a file offers "commit to a new branch and open a pull request" and a diff preview; Add a file can only commit to the current branch (Codex, Claude; `repo-new-file`, `edit-file`).
2. The two forms use different widths and layouts, so the action row moves between them (Codex).

## Scope

- Reuse the edit page's "Commit to" choice and branch-name field on new file and upload, keeping the content when the choice changes.
- One editor width, section spacing and action row for new, upload, edit and preview.

## Files

- `internal/view/pages/new_file.templ`, `edit_file.templ`; `internal/handler/repo_files_handler.go`
- `mockups/new_file.html`, `edit_file.html`

## Acceptance criteria

- [x] A new file can go to a new branch with a pull request
- [x] New and edit file share one layout
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.

2026-12-11 (Claude): shipped. Add a file uses the edit page's "Commit to" fieldset (`commitTargetFields`) and redirects
a new-branch commit to the pull request form; both pages are `max-w-5xl` with the message and target in one card and the
same action row. The edit page has no upload, so "upload" shares the new file page's layout. The choice is hidden in an
empty repository.
