# 02: Working out the changes

Created: 2026-12-25
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Matching; Preview, then apply; People and teams that don't exist here)

## What to build

- A read-only plan from a file, a scope and the remove option: one entry per item with its state, field changes and
  warnings, plus a digest.
- Allowlist and reviewer lookup that collects unknown names instead of stopping, next to `resolveAllowances`. The forms
  keep refusing them.
- Validation shared with the forms, moved out of handlers where needed (`validLabelColor`, the review count).

## Files

- `internal/service/repo_settings_file_plan.go`, `branch_protection_rules.go`, `ci_environment_service.go`,
  `label_service.go`, `internal/handler/label_handler.go`

## Acceptance criteria

- [x] New, Changed, Unchanged and Not in file are right for every section, and missing sections and fields are kept
- [x] A repository's own export plans no change
- [x] Unknown people, teams of another organization and reviewers without access give a warning that names them
- [x] The digest changes when the file, the option or the repository's settings change
- [x] The label, branch rule and environment forms behave as before
