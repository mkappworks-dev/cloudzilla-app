# 02: Transfers made in admin mode

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Transfer; Q2)

## What to build

- Migration for `repo_transfers.by_admin`
- `TransferRepo`, `transferTarget` and `incomingTransfer`

## Acceptance criteria

- [ ] A user can see and accept an offer made in admin mode
- [ ] It lapses when the requester stops being an active superadmin, or the repository's owner changes
- [ ] An ordinary offer keeps today's rule
- [ ] Admin mode moves a repository into an organization the admin doesn't own; without it that is refused
- [ ] An offer to a suspended account is refused
