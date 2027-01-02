# 01: Show a commit's note on the commit page

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: None

Spec: [../spec.md](../spec.md) (Notes, questions 3 and 4)

## What to build

- A `CodeService` method that returns the note of one commit through a `RefView`, within the limits.
- The note on the commit page, in the layout chosen in question 4. The mock keeps only that layout.

## Files

- `internal/service/code_service_notes.go`, `internal/handler/repo_page_handler.go`, `internal/view/viewmodels_repo.go`, `internal/view/pages/commit.templ`
- `mockups/commit.html`, `mockups/COVERAGE.md`, `mockups/index.html`, `docs/code-browser.md`, `docs/private-branches.md`

## Acceptance criteria

- [x] A note written by `git notes add` and pushed shows on its commit, at every fan-out level
- [x] A commit the viewer can't see answers exactly as a missing one, with a note or without
- [x] Markup in a note shows as text; a long and a binary note say so
- [x] A broken or oversized notes tree doesn't fail the page
