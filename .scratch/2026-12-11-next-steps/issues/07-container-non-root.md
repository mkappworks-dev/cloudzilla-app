# 07: Run the container as a non-root user

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: M · Evidence: verified

## Evidence

- `Dockerfile` has no `USER` directive; `ENTRYPOINT ["/app/cloudzilla"]` runs as root
- The server parses untrusted packs, zips (import) and YAML (CI)

## User impact

Any bug in pack, LFS or archive handling runs as root with write access to the whole `/data` volume.

## What to build

- [x] Image runs as a dedicated user
- [x] An upgrade path for existing root-owned volumes (entrypoint that fixes ownership then drops privileges, or a documented `chown`)
- [x] `/readyz` storage probe still fails clearly on a wrong owner

## Comments

Claude, 2026-12-11: the image runs as `cloudzilla`, UID/GID 1000, with `/data` owned by it, so a new named volume
inherits that ownership and `docker exec`/`compose run` of `cz-admin` write files the server can read. Upgrade path is
a documented one-time `chown` (`docs/deployment.md#running-as-a-non-root-user`) rather than a root entrypoint that
drops privileges, which would leave `cz-admin` running as root. Checked live with the built image: a root-owned volume
stops startup at `failed to load/generate host key: ... permission denied`; after the documented `chown` the server
starts and `/readyz` is all `ok`; a fresh named volume is owned by 1000. `/readyz`'s storage failure now logs the UID
that must own `git.repos_root`.
