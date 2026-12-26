# 01: Held names

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Names)

## What to build

Migration 208 with `user_aliases`, `owner_moves` and the owner-name triggers extended; `ownerNameTakenCond`;
`accounts.username_hold`.

## Acceptance criteria

- [x] A held name is refused, in any case, by setup, registration, signup, invitation, admin create, Google, LDAP/SAML, org create and org rename; Google moves on to the next number
- [x] After the hold the name can be taken, and its alias goes with it
- [x] Deleting the account keeps the hold and drops the link to the user
