# 04: Settings section and what refused people see

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03

Spec: [../spec.md](../spec.md) (Approved contributors, What people see, Audit)

## What to build

- The Contributions section with its three parts, and its routes.
- The line in place of buttons, forms and the comment box, and the **+** menu.
- The `contributor_approved` notification, in the inbox and by email.
- The note on a banned author's pull request.

## Files

- `internal/router/router.go`, `internal/handler/contribution_handler.go`, `repo_page_handler.go`, `compare_page_handler.go`
- `internal/view/pages/`, `internal/view/fragments/`, `internal/view/create_menu.go`, `internal/view/viewmodels_*.go`
- `internal/service/notification_service.go`, `email_service.go`
- `mockups/settings.html`, `pulls.html`, `pull_new.html`, `compare.html`, `issues.html`, `issue_detail.html`, `discussions.html`, `discussion_detail.html`, `pr.html`, `shell.js`, `COVERAGE.md`

## Acceptance criteria

- [ ] Only people with manage access reach the section, and no token does
- [ ] Adding an account notifies it once, and not when it can already write or no level uses the list
- [ ] A form sent after the level changed keeps its text
- [ ] Pages and mocks match in light and dark at 1440, 820 and 390
