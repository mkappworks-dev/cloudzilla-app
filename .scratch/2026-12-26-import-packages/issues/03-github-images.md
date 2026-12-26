# 03: Images from GitHub

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Access; Which packages; Names; Images; Job, report and API)

## What to build

`include: ["packages"]` on a github.com import brings the linked images and reports the other types. First settle against the live API what the spec lists as not checked for GitHub.

- Migration (205, check again): `imports.with_packages`. Model, store, `HasMetadata`, `ImportRequest`, the API's `include`, the refusal of GitHub Enterprise Server and of mirrors.
- Check of the package list, with a message that names `read:packages`.
- The `images` stage: list by owner, filter by repository ID, visibility, names, tags newest first, every image as a whole. Left-out lines for the other types.
- Kinds `package` and `package_tag` in the report.

## Files

- `internal/service/import_github.go`, `import_stages.go`, `import_records.go`, `import_service.go`, `internal/model/import.go`, `import_item.go`, `internal/store/import_store.go`, `internal/handler/repo_import_handler.go`, new `internal/service/import_packages.go`

## Acceptance criteria

- [ ] An index with two platforms and attestations, a single image, a `.sig` tag and a `sha256-…` tag arrive with identical digests and can be pulled through `/v2`
- [ ] Packages of the owner that belong to another repository or to none don't arrive
- [ ] A fine-grained or insufficient token fails the check and creates nothing
- [ ] A private package into a public Repository is a problem; it arrives after a retry once the Repository is private
- [ ] A taken name, the name of another Repository and an invalid name are problems, with the same text for the first two
- [ ] A renamed import maps `app/worker` to `app2/worker`
- [ ] A missing platform, schema 1, sha512, an oversized layer and a manifest tree over the bounds are problems of that tag alone
- [ ] A layer's `urls` are never requested
- [ ] npm, Maven, RubyGems, NuGet and `docker` packages are counted as left out
- [ ] Webhook, notification, activity, Run and pull count tables are unchanged
