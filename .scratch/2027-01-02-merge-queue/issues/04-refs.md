# 04: Queue refs

Created: 2027-01-02
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Refs, Private branches)

## What to build

`refs/queue/<number>`: hidden in `gittransport`, `refViewStorer` and every listing; refused in `PushVet`; readable through a `RefView` that sees the pull request.

## Acceptance criteria

- [x] A test covers each listing that hides `refs/pull/`
- [x] A push to `refs/queue/` is refused over HTTP and SSH
