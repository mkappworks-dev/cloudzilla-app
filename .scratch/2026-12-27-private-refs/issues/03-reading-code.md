# 03: Reading code

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (The read check; Every read path)

## What to build

- `CodeService` read methods take a `RefView` in place of `owner, repoName`.
- The commit page, `.patch` and `.diff` go through `resolveRef`.
- Handlers get the view with the repository; the Branches page, pickers, counts and `NewestBranchAhead` use it.
- `GetBlobByHash` is limited to the edited branch's history.

## Files

- `internal/service/code_service*.go`
- `internal/handler/handler.go`, `base_page.go`, `repo_page_handler.go`, `repo_files_handler.go`,
  `repo_files_conflict.go`, `repo_commit_handler.go`, `repo_read_api_handler.go`, `compare_page_handler.go`,
  `ref_handler.go`, `palette_handler.go`, `file_tree_handler.go`

## Acceptance criteria

- [ ] Hidden branch, hidden SHA and missing ref get the same answer on every code route, page and API
- [ ] No `CodeService` read of a repository is left without a view; each `FullView` has a reason that isn't a response
- [ ] A repository without private branches renders as before
