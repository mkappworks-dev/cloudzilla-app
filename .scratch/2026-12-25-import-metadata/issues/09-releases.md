# 09: Releases and their files

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 06

Spec: [../spec.md](../spec.md) (Releases)

## What to build

- Releases with drafts, flags and dates; files through `ReleaseAssetService`; GitLab links.

## Files

- `internal/service/release_asset_service.go`, `internal/service/import_records.go`

## Acceptance criteria

- [ ] Notes, files, sizes and SHA-256 match the source
- [ ] A file over the size limit or the quota is a problem on that file, and the release stays
- [ ] The redirect to the file host carries no token
- [ ] A GitLab link to another origin becomes a link in the notes
- [ ] No release event, webhook or notification is created
