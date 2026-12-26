# 05: Generic packages from GitLab

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md) (GitLab generic files)

## What to build

The `package_files` stage. First settle whether `read_api` downloads files; if not, change the scopes in the spec and form steps.

- An upload path of `PackageService` for the import: no uploader, the source's dates, the expected SHA-256.
- Kind `package_file`.

## Files

- `internal/service/package_service.go`, `internal/store/package_store.go`, `import_gitlab.go`, `import_packages.go`

## Acceptance criteria

- [ ] Files, versions and dates match, and the SHA-256 is the one the API names
- [ ] The redirect to object storage carries no token
- [ ] Of several files with one name the newest arrives, and the others are left out
- [ ] A name with `+`, a name used by another Repository, and a file over `packages.max_file_bytes` are problems
- [ ] A stop between writing a file and recording it ends without a duplicate or a problem
- [ ] A file uploaded after the start is left out
