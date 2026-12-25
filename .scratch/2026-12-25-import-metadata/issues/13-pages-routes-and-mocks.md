# 13: Form, status page, banner, routes and mocks

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 11, 12, stream 05 merged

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

- [ ] Every route refuses access tokens and OAuth-app tokens
- [ ] The status page is 404 to anyone but the importer and the repository's admins
- [ ] A private source and a public repository need a confirmation
- [ ] The options and the mirror switch exclude each other, on the form and on the server
- [ ] The form works without JavaScript
- [ ] Mocks and pages match in light and dark at 1440, 820 and 390
