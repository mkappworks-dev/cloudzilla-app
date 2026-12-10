# 05: File search in the palette

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Modes, Server)

**What to build:** `/` mode in a repository scope: one fetch of `GET /search/palette/files` for the default branch's paths, then fuzzy matching in the browser.

**Blocked by:** 03

- [ ] JSON from `CodeService.ListAllFiles` on the default branch, with a `truncated` flag past the 2000 cap
- [ ] Same `CanRead` check as the repository page; unreadable or missing answers `404`; an empty repository answers an empty list
- [ ] `Cache-Control: private, no-store`; charged to `search`
- [ ] Fetched once per palette open per repository; rows link to `/{owner}/{repo}/blob/{default branch}/{path}`
- [ ] Outside a repository scope `/` shows "Open a repository to search its files."
- [ ] A truncated list says so in the palette
- [ ] Handler tests: unreadable `404`, empty repository, truncation flag
- [ ] `docs/configuration.md` names the route under the `search` bucket
