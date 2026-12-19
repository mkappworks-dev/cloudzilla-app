# Wiki history on phones and search results

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 60–62; Claude shard 2 (finding 24), shard 5 (30) and shard 6 (8–11). States `w11-wiki-history`, `w11-wiki-search`, `w11-wiki-search-empty`, `new-wiki-page-footer`, `wiki`.

## Problem

At 390 history cuts the message to "Add Ho…" while the hash and Changes keep their room. Search hits show raw Markdown ("See [the README](../)") and repeat the title as a slug. The empty result is one grey sentence. On narrow widths the search box sits above the new-page form and reads as part of it.

## Scope

- History messages wrap above the hash and Changes at 390
- Snippets strip Markdown; the slug shows only when it differs
- The empty result uses the shared empty box with Create page and Clear search
- Search and the page list sit together after the form

## Acceptance criteria

- [ ] No history message truncates at 390
- [ ] Snippets show plain text
- [ ] Mock and real match in both themes
