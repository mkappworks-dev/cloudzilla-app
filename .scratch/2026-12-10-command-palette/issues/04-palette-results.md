# 04: Server results for the palette

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Modes, Server)

**What to build:** `GET /palette/results` returning repository, issue, pull request, user and organization rows for the default, `#` and `@` modes, scoped to a repository or owner.

**Blocked by:** 03

- [ ] Handler → `SearchService` → `SearchStore`; issue and pull queries take an optional owner or repository filter in SQL; `#42` matches the number in scope
- [ ] `readableBy` and `issueVisibleTo` apply; user rows carry username and avatar only
- [ ] A scope the viewer can't read answers `404`, the same as a missing one
- [ ] `Cache-Control: private, no-store`; `classifyRequest` charges the route to `search`; a `429` shows a line in the palette
- [ ] Requests debounced 150 ms and replace the one in flight; nothing is fetched under 2 characters
- [ ] Store tests: scoped search, number match, private repository and private issue hidden from a stranger
- [ ] Handler tests: unreadable scope `404`, rate-limit classification
- [ ] `docs/configuration.md` names the route under the `search` bucket
