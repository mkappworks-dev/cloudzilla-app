# 03: Refuse repository transfer outside a token's targets

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md)

**What to build:** a target-limited token can transfer a targeted repository only into an organization among its
targets.

**Blocked by:** None (can start immediately).

- [ ] Transfer to the caller's account or another user answers `403`, with no pending offer
- [ ] Transfer to an untargeted organization answers `403` and moves nothing
- [ ] Transfer to a targeted organization works as before
- [ ] Tokens without targets and sessions are unaffected
- [ ] `docs/access-control.md` and `docs/api-reference.md` state the transfer rule
- [ ] Router tests cover each refusal and the allowed case
