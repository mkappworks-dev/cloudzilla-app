# 02: SSH remotes via git-lfs-authenticate

Created: 2026-12-09
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md)

**What to build:** A user with an SSH remote uses LFS with only their key.

**Blocked by:** 01

- [x] git-lfs-authenticate for upload and download, with and without a leading slash
- [x] User keys and deploy keys (read_only refuses upload)
- [x] git-lfs-transfer stays rejected and the client falls back
- [x] lfs.enabled false fails with a message
