# 03: LFS quota

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md)

**What to build:** An owner at their LFS quota is refused with a message naming usage and quota.

**Blocked by:** 01

- [ ] quota.user.lfs_bytes and quota.org.lfs_bytes, default off
- [ ] Distinct objects across the owner's live Repositories, once; superadmin personal exempt; exactly at quota allowed
- [ ] 507 at batch; checked again at PUT
- [ ] Usage shown where package or storage usage is shown
