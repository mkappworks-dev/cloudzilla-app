# 02: Tag rules: API and settings

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (API and access, Web forms)

## What to build

- The mock first: a Tag protection section and its dialog in `mockups/settings.html`, shown to the user.
- The JSON routes, and the settings section on them, with add, edit and remove.
- The tag list without Delete where a rule refuses the viewer.

## Files

- `internal/router/router.go`, `internal/handler/tag_protection_handler.go`
- `internal/view/pages/repo_settings.templ`, `internal/view/fragments/`, `internal/view/viewmodels_repo.go`
- `mockups/settings.html`, `mockups/refs.html`, `mockups/COVERAGE.md`

## Acceptance criteria

- [x] Every route needs `CanManage` and refuses OAuth and Workflow tokens
- [x] A bad glob, an unknown name and a repeated pattern answer `422` in the dialog
- [x] Changes are audited
- [x] Mock and page checked in light and dark at 1440, 820 and 390
