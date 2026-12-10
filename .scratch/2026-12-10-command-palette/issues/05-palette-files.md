# 05: File search in the palette

Created: 2026-12-10
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Modes, Server)

**What to build:** `/` mode in a repository scope: one fetch of `GET /search/palette/files` for the default branch's paths, then fuzzy matching in the browser.

**Blocked by:** 03

- [x] JSON from `CodeService.ListAllFiles` on the default branch, with a `truncated` flag past the 2000 cap (`ListAllFilesTruncated`; the cap logic is unit-tested)
- [x] Same `CanRead` check as the repository page; unreadable or missing answers `404`; an empty repository answers an empty list
- [x] `Cache-Control: private, no-store`; charged to `search`
- [x] Fetched once per palette open per repository; rows link to `/{owner}/{repo}/blob/{default branch}/{path}`
- [x] Outside a repository scope `/` shows "Open a repository to search its files."
- [x] A truncated list says so in the palette
- [x] Handler tests: unreadable `404`, empty repository, truncation flag
- [x] `docs/configuration.md` names the route under the `search` bucket
