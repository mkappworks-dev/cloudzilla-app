# 09: Glossary, docs sweep and mock index

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 02, 04, 06, 08

Spec: [../spec.md](../spec.md).

## What to build

- `GLOSSARY.md`: **Divergence** (how many commits a branch is ahead of and behind another, capped when the history is
  long) and **Merge commit** if it isn't defined, under "Repositories"; use the terms in the docs the earlier tickets
  wrote.
- A read-through of the `docs/code-browser.md` sections that tickets 02, 04, 05, 06 and 08 wrote: one voice, no duplicated
  limits, the URL table updated (`/commit/{sha}.patch`, `.diff`; the refs and commits query parameters), and the
  CodeService key-methods list updated (`ListBranchPage`, `Divergence`, `FilterCommits`, `WriteCommitPatch`,
  `CommitFiles`). If `docs/list-pattern.md` exists by then (list-filtering-and-triage ticket 01), link the history bar
  from it as a second filter-bar implementation.
- `mockups/index.html` and `mockups/COVERAGE.md`: the new mock-only states and hash switches are listed beside the pages
  they belong to.
- `docs/api-reference.md`: only if a token can reach the patch routes after ticket 05; otherwise one sentence that they
  are session-only like the archive route.
- Delete this spec's remaining "follow-up" mentions that became true, and record in the spec's comments anything the
  tickets changed (the final cap figures from tickets 01 and 03).

## Acceptance criteria

- [x] Every new term in the docs is in the glossary under the same name
- [x] `docs/code-browser.md` has no stale "one file per commit" or "last commit is a hash only" sentence
- [x] `npm run fmt:check` passes; no link in the changed docs is dead

## Comments

**Claude, 2026-12-18.** Done. Notes:

- **Glossary.** **Divergence** and **Merge commit** under Repositories; **Qualifier** now covers the commit history
  search, whose free text matches the message rather than titles.
- **`docs/code-browser.md`.** The URL notes name the history `q` and the refs page's `q`, `sort` and `page` (20 a
  page); the key methods gained `ListBranchPage`, `Divergence`, `CommitFile` and `CommitFiles` (`FilterCommits` and
  `WriteCommitPatch` were already listed); the push protection sentence names Upload files. Each limit (patch 50 MB,
  upload 25 MB / 100 files / 100 MB, divergence 2,000, history 10,000 commits / 1.5 s) is stated once. No "one file per
  commit" or hash-only row text was left. `DivergenceMany` has no caller outside its tests, so it isn't listed.
- **Token access to the patch routes.** `optAuthMW` serves a PAT or OAuth-app token through `serveScoped`, and
  `acceptedScopes` admits no `/{owner}/{repo}/commit/…` or `/archive/…` path (a throwaway `ScopeAllows` test with
  `repo:read`, `repo:write` and `repo:admin` returned false for `.patch`, `.diff` and the archive), so a token gets 403
  `insufficient_scope` instead of falling back to anonymous. `docs/api-reference.md` says so under Reading code.
- **Mocks.** `mockups/index.html` lists the hash switches on the Commits, Commit, Branches and tags, Add a file and
  Upload files cards, and names the Add a file card as the page does; `COVERAGE.md` already listed each state.
- `docs/list-pattern.md` links the history bar as a second filter-bar implementation. In passing, a dead
  `pr-merge.md#rules-beyond-reviews-and-checks` anchor in `docs/api-reference.md` now points at the merge box section.
- Ticket 04's header names a `#state=merges` mock switch that `commits.html` never had; the merge rows are in its
  default data.
