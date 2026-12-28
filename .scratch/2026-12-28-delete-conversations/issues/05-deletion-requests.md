# 05: Authors ask, administrators decide

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

- The setting, in the page and the settings file.
- Asking, withdrawing, approving and declining; the list in Settings; the three notifications.

## Files

- `internal/service/`, `internal/store/`, `internal/view/pages/repo_settings_contributions.templ`, `internal/service/repo_settings_file_*.go`

## Acceptance criteria

- [ ] Banned people and non-authors are refused
- [ ] A declined author cannot ask again; one who withdrew can
- [ ] Only the author and administrators see that a request waits
- [ ] Messages carry no title and no reason
