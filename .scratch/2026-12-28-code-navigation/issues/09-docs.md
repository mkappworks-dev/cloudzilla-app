# 09: Leak test, docs and measurements

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 05, 06, 07, 08

Spec: [../spec.md](../spec.md) (all)

## What to build

- `TestPrivateBranch_NoRouteLeaksIt` knows the new route; the "Every read path" table names it.
- `docs/code-navigation.md`, `code-browser.md`, `pr-merge.md`, `configuration.md`, `private-branches.md`,
  `architecture.md`, the CLAUDE.md list, `GLOSSARY.md`, and an ADR for matching by name with an index per file content.
- The stream's page: criteria and Status.

## Acceptance criteria

- [ ] The docs say which languages work and what isn't supported
- [ ] Build and lookup times on a large repository are in the PR
- [ ] Unit and integration tests, lint and format pass; `/code-review` and `/security-review` findings are fixed
