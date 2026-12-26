# 05: Admin page: defaults and Enforce

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 04

Spec: [../spec.md](../spec.md) (Modes, Pages, Access and audit)

## What to build

- `/admin/secret-scanning` with default modes, the required choices and the default paths, and its tab on the admin pages.
- A change queues a re-check for every repository it affects.

## Files

- `internal/handler/`, `internal/router/router.go`, `internal/view/pages/`
- `mockups/admin_secret_scanning.html`

## Acceptance criteria

- [x] Only a superadmin reaches the page and its writes; like the other instance settings it needs no admin mode
- [x] Enforcing a rule overrides weaker repository modes at once, and its row on their page says so
- [x] One dropdown per rule sets the mode and whether it is required; a posted required `off` is refused
- [x] Page and mock checked in light and dark at 1440, 820 and 390
