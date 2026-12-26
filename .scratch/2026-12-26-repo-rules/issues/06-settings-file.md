# 06: Settings file

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 03

Spec: [../spec.md](../spec.md) (Settings file)

## What to build

- `tag_rules` and `push_rules` in the export, the preview and the import.

## Files

- `internal/service/repo_settings_file_parse.go`, `repo_settings_file_plan.go`, `repo_settings_file_service.go`
- `internal/model/` (the file's structs), `docs/settings-file.md`, `mockups/settings-json.js`

## Acceptance criteria

- [ ] Importing a repository's own export changes nothing
- [ ] A file without the sections leaves both alone
- [ ] A list that loses its last name stays closed, and the preview says so
- [ ] Values go through the same checks as the forms, with the line number in the error
- [ ] The preview warns when an earlier tag rule already covers a new one
