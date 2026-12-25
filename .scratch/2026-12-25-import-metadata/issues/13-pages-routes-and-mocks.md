# 13: Form, status page, banner, routes and mocks

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: stream 05 merged

Spec: [../spec.md](../spec.md) (Pages and routes)

## What to build

- Merge `main` with stream 05, then the `/api/v1` routes.
- The form's options, the status page with report, Cancel and Retry, the repository banner, and Imported contributions in account settings.
- Mocks: `repo_import.html` in every state, `settings.html`, a repository page with the banner, and issue and pull request pages with outside authors, in both states of a claim.

## Files

- `internal/router/router.go`, `internal/handler/repo_import_handler.go`, `internal/handler/repo_import_page_handler.go`
- `internal/view/pages/repo_import.templ`, `internal/view/pages/settings.templ`
- `mockups/`, `mockups/COVERAGE.md`, `mockups/index.html`

## Acceptance criteria

- [x] Every route refuses access tokens and OAuth-app tokens
- [x] The status page is 404 to anyone but the importer and the repository's admins
- [x] A private source and a public repository need a confirmation
- [x] The options and the mirror switch exclude each other, on the form and on the server
- [x] The form works without JavaScript
- [x] Mocks and pages match in light and dark at 1440, 820 and 390
- [ ] The `/api/v1` JSON routes exist

## Progress

Everything but the JSON routes is done. Left, once stream 05 is on main: merge main, re-check the migration number, and
put `POST /imports` (with `provider` and `include`), `GET /imports/{id}` (with counts, problems and waiting time),
`POST /imports/{id}/cancel` and `POST /imports/{id}/retry` under `/api/v1`. They refuse tokens like the form routes.
