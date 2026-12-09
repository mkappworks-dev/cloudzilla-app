# 05: Forks, templates and merges carry links

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md)

**What to build:** A fork, a template copy and a merged fork pull request have their LFS files.

**Blocked by:** 01, 03

- [ ] Fork and template copy links, refused if over quota
- [ ] All three merge methods link head objects at merge; nothing at PR open
- [ ] Merge refused when it would exceed the base owner's quota; a missing object does not block
