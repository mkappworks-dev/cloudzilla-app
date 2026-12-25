# 04: The buttons, the dialog and the preview

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Preview, then apply; Routes). Mock: `mockups/settings.html`, `mockups/settings-json.js`.

## What to build

- Export and Import beside Add rule in Branch protection, and the Settings file card in General.
- One dialog for both scopes: choose or drop a file, the error, the preview, the remove option and Apply with its count.
- The notice when settings changed since the preview.
- Mock changes where the spec goes further than the mock: what a removal costs, a list left with nobody in it, the
  changed-since notice, a file with nothing to change, and the export using the spec's field names.

## Files

- `internal/view/pages/repo_settings.templ`, `internal/view/fragments/`, `internal/view/viewmodels_*.go`
- `internal/handler/repo_settings_file_handler.go`, `internal/router/router.go`
- `mockups/settings.html`, `mockups/settings-json.js`, `mockups/COVERAGE.md`

## Acceptance criteria

- [ ] The page matches the mock, and works with the keyboard and by dropping a file
- [ ] HTML in a label name or pattern shows as text
- [ ] The count on Apply follows the remove option, and Apply is off when there is nothing to change
- [ ] Mocks and pages checked in light and dark at 1440, 820 and 390
