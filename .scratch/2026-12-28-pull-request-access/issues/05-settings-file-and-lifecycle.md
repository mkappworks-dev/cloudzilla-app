# 05: Settings file, transfer and deletion

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 01, 03

Spec: [../spec.md](../spec.md) (Settings file, Lifecycle)

## What to build

- The `contributions` section: export, preview, import.
- Team entries dropped on a transfer, and a ban on the new owner removed, in both transfer paths.

## Files

- `internal/model/repo_settings_file.go`, `internal/service/repo_settings_file_*.go`, `internal/store/repo_settings_store.go`
- `internal/store/repo_store.go`, `repo_transfer_store.go`

## Acceptance criteria

- [x] A repository's own export imports with nothing to change
- [x] Unknown, unreadable and banned names are left out with a warning
- [x] The export holds no bans
- [x] A transfer, a username rename, an account deletion and a team deletion do what the spec says
- [x] A fork and a template copy start with the defaults
