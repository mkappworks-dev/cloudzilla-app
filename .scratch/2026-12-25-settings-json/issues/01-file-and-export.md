# 01: The file format and export

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (The file; Limits and access; Routes)

## What to build

- The file's structs, a strict parser with errors that name the line or field, and the export of both scopes.
- `RepoSettingsFileService` in `internal/service/`, wired into `Services`, checking `CanManage` itself.
- `GET /{owner}/{repo}/settings/export`, as an attachment.

## Files

- `internal/model/repo_settings_file.go`, `internal/service/repo_settings_file_service.go`, `services.go`
- `internal/handler/repo_settings_file_handler.go`, `internal/router/router.go`

## Acceptance criteria

- [ ] Both scopes export every field in a stable order
- [ ] The export holds none of the things the spec rules out, tested on a repository that has them all
- [ ] Unknown fields, repeated items, trailing data, other versions and files over a limit are refused with a clear error
- [ ] A reader and a writer get `403`; somebody who can't see a private repository gets `404`
