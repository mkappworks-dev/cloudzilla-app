# 04: Collapse generated and -diff files in diffs

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Diffs, questions 1 and 2)

## What to build

- `Generated` and `DiffOff` on `FileDiff`, filled for commit, pull request and comparison diffs, and `generated` in the JSON.
- The badges and the collapsed state on the commit page, the Files tab and the New pull request preview.
- `linguist-language` for highlighting.

## Files

- `internal/service/`: `code_service_commit.go`, `code_service_merge.go`, `code_service_since.go`, `code_service_highlight.go`, `code_service_api.go`
- `internal/view/`: `viewmodels_repo.go`, `fragments/commit_file_diff.templ`, `pages/pr_files.templ`, `pages/pull_compare.templ`
- `mockups/`: `commit.html`, `pr_files.html`, `compare.html`, `pull_new.html`, `COVERAGE.md`
- `docs/code-browser.md`, `docs/pr-merge.md`, `docs/api-reference.md`

## Acceptance criteria

- [x] A pull request can't mark its own files
- [x] A marked file opens to its whole diff, and a comment on one of its lines works
- [x] `.patch` and `.diff` are byte for byte what they were
- [x] Pages and mocks match in light and dark at 1440, 820 and 390
