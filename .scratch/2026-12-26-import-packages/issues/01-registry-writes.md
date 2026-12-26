# 01: Registry writes for an import

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Images; Layers; Dates, people, side effects)

## What to build

The registry can take a whole image from a caller inside the server, without `docker push` and its per-user caps. No network yet.

- A layer from a reader: spool, hash, size and digest check, `storeBlob`. A layer that a package of the same Repository links is linked without reading; one linked only elsewhere is not.
- An image: all its manifests, tag, dates and `import_items` row in one transaction, which locks and renews the link rows and names the layers the sweep took. The first image links the pending package. A tag that exists is never moved.
- Pending packages with an expiry that can be extended, outside `registry.max_pending_per_user`.
- Lookup of the target Repository for a name, by the rules under Names, sharing code with `linkPending`.

## Files

- `internal/service/registry_blob_service.go`, `registry_manifest_service.go`, `registry_link.go`, `internal/store/registry_store.go`, `registry_manifest_store.go`, `import_item_store.go`

## Acceptance criteria

- [ ] An image written this way is read back through `/v2` by tag and digest with the same bytes, and a manifest with a `subject` shows up in the referrers API
- [ ] The digest of a layer in another Repository's package doesn't link it: the reader is read, and wrong bytes are refused
- [ ] With a short grace and a sweep between layer and manifest, the write names the missing layer and succeeds after it is sent again
- [ ] A failed transaction leaves no manifest, tag or item row, and the sweep removes the pending package
- [ ] A tag pushed here meanwhile keeps its digest
- [ ] `package_blobs.created_at` is the time of writing, whatever the source's dates
- [ ] Upload sessions, bytes in flight and pending packages of the user's own pushes are unaffected
