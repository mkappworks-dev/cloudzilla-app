# 01: Push and clone LFS over HTTPS

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md)

**What to build:** A user pushes and clones LFS files over an HTTPS remote with a real git lfs client.

**Blocked by:** None (can start immediately)

- [ ] Migration, store and service; objects at lfs/<oid> on the Backend with per-Repository links
- [ ] Batch upload and download, GET and PUT, with the spec's status and per-object codes
- [ ] Anonymous download of public Repositories; token auth with repo:read / repo:write and targets; action tokens
- [ ] CSRF, rate limit, body limit, deadline, alias redirect and setup behaviour; locks answer 404
- [ ] Archived and mirror Repositories refuse upload
- [ ] lfs.enabled and lfs.max_object_bytes
- [ ] An oid known but not linked cannot be downloaded or linked without the bytes
