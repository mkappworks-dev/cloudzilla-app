# 09: Glossary, docs sweep and mock index

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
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

- [ ] Every new term in the docs is in the glossary under the same name
- [ ] `docs/code-browser.md` has no stale "one file per commit" or "last commit is a hash only" sentence
- [ ] `npm run fmt:check` passes; no link in the changed docs is dead
