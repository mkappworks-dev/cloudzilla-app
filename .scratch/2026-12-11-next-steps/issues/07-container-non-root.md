# 07: Run the container as a non-root user

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: M · Evidence: verified

## Evidence

- `Dockerfile` has no `USER` directive; `ENTRYPOINT ["/app/cloudzilla"]` runs as root
- The server parses untrusted packs, zips (import) and YAML (CI)

## User impact

Any bug in pack, LFS or archive handling runs as root with write access to the whole `/data` volume.

## What to build

- [ ] Image runs as a dedicated user
- [ ] An upgrade path for existing root-owned volumes (entrypoint that fixes ownership then drops privileges, or a documented `chown`)
- [ ] `/readyz` storage probe still fails clearly on a wrong owner
