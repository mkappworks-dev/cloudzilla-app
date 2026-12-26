# 04: Push rules on web commits and merges

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 03

Spec: [../spec.md](../spec.md) (Every server-side path, Web forms; Q4, Q5)

## What to build

- The checks for every row of the spec's table that isn't `git push`.
- Branch rules on the profile README editor, which has no check today.
- A merge block for a fork pull request that a rule refuses.
- The message pattern and protected path notes on the editor and upload pages.

## Files

- `internal/handler/repo_files_handler.go`, `repo_upload_handler.go`, `profile_readme_handler.go`,
  `repo_fork_sync_handler.go` (`pushCheck`), `ref_handler.go`, `pull_handler.go`, `stack_merge.go`,
  `pull_resolve_restack_handler.go`, `pull_merge_inputs.go`
- `internal/service/branch_protection_rules.go` (`CheckCreate`), `code_service_refs.go`, `release_service.go`
- `mockups/new_file.html`, `edit_file.html`, `upload_file.html`, `pr.html`

## Acceptance criteria

- [ ] One test per row of the table, the exempt ones included
- [ ] A branch or tag can't be created through the API at a commit a push was refused for
- [ ] A fork pull request with a protected path merges for a listed person and not for another writer, by every method
- [ ] An in-repository pull request with a listed person's protected change merges for any writer
- [ ] The profile README editor obeys a rule that requires a pull request
