# 05: Push rules: API and settings

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 02, 03

Spec: [../spec.md](../spec.md) (Push rules, API and access)

## What to build

- The mock first: a Push rules section in `mockups/settings.html`, shown to the user with ticket 02's.
- `GET` and `PUT` `/api/v1/repos/{owner}/{repo}/push-rules`, and the settings form on them.

## Files

- `internal/router/router.go`, `internal/handler/push_rule_handler.go`
- `internal/view/pages/repo_settings.templ`, `internal/view/fragments/`
- `mockups/settings.html`, `mockups/COVERAGE.md`

## Acceptance criteria

- [x] Every route needs `CanManage` and refuses OAuth and Workflow tokens
- [x] A bad size, glob, expression or name answers `422` next to its field
- [x] Changes are audited with the old and new values
- [x] Mock and page checked in light and dark at 1440, 820 and 390
