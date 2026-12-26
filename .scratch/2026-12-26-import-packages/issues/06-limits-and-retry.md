# 06: Limits, interruption and retry

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Limits; Layers; Job, report and API)

## What to build

Large imports stop where they should and continue where they stopped.

- `import.max_package_bytes` in the configuration (default 50 GiB, `0` = none, negative refused at startup) and the owner's package quota, both checked before an image's first download. One `package_limit` line ends the package stages.
- `import.max_records` for packages, tags and files.
- Write access, name and visibility of the Repository read again before each image and file.

## Files

- `internal/config/config.go`, `internal/service/import_packages.go`, `import_stages.go`, `internal/store/import_item_store.go` (`Report`)

## Acceptance criteria

- [ ] The first image that doesn't fit isn't downloaded at all, and the report has one line
- [ ] A retry after raising the limit brings the rest and downloads no finished layer again
- [ ] A stop inside a layer, between layers and before the item row each end like an uninterrupted run
- [ ] Cancel during a layer stops at once; what arrived stays, and no unfinished image is visible
- [ ] A tag or package deleted here isn't brought back by a retry, also after the Repository was renamed
- [ ] A sweep during the import with a short `registry.gc_grace` loses nothing
- [ ] Making the Repository public during the import stops private packages from then on
