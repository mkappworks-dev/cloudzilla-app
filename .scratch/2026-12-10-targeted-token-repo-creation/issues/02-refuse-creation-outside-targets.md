# 02: Refuse repository creation outside a token's targets

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md)

**What to build:** a target-limited token gets `403` when it would create a repository anywhere but an organization
among its targets: plain creation and creation from a template in the caller's account, and forking into it.

**Blocked by:** None (can start immediately).

- [ ] `POST /api/repos` and `POST /api/repos/from-template` answer `403` and create nothing
- [ ] Fork answers `403` when the destination is the caller's account, named or defaulted, JSON or not
- [ ] Fork and `POST /api/orgs/{org}/repos` into a targeted organization still work
- [ ] A repository-only target in an organization doesn't allow creating there
- [ ] Tokens without targets and sessions are unaffected
- [ ] `docs/access-control.md` and `docs/api-reference.md` state the creation rule
- [ ] Router tests cover each refusal and the allowed cases
