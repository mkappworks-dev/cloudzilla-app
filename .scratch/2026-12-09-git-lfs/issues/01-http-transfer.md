# 01: Push and clone LFS over HTTPS

Created: 2026-12-09
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md)

**What to build:** A user pushes and clones LFS files over an HTTPS remote with a real git lfs client.

**Blocked by:** None (can start immediately)

- [x] Migration, store and service; objects at lfs/<oid> on the Backend with per-Repository links
- [x] Batch upload and download, GET and PUT, with the spec's status and per-object codes
- [x] Anonymous download of public Repositories; token auth with repo:read / repo:write and targets; action tokens
- [x] CSRF, rate limit, body limit, deadline, alias redirect and setup behaviour; locks answer 404
- [x] Archived and mirror Repositories refuse upload
- [x] lfs.enabled and lfs.max_object_bytes
- [x] An oid known but not linked cannot be downloaded or linked without the bytes
