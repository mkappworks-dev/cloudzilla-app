# 04: The old name leads to the account

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Old name)

## What to build

Resolution of `user_aliases` for profiles, `/api/v1/users`, repositories on every transport and the registry; stop
redirecting and release in the service.

## Acceptance criteria

- [ ] Each row of the spec's table holds, over HTTP and SSH
- [ ] A private repository under the old name answers a stranger as a missing one
- [ ] After stop redirecting nothing leads from the old name to the account, and the name is still held
- [ ] After release someone else can take the name and gets none of the old account's repositories, images or tokens
