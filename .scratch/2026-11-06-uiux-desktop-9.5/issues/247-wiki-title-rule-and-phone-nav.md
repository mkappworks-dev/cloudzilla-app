# Wiki: title rule contradicts itself; page list and Search on phones

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 33 and 83; Claude shard 2 (21), shard 5 (39)
and shard 6 (32). States `new-wiki-page`, `edit-wiki-page`, `new-wiki-page-footer`, `wiki`, `w11-wiki-search`,
`w11-wiki-search-empty`.

## Problem

The rule reads "Letters, numbers, hyphens and underscores … Spaces become hyphens" (`wikiNamingRule`), so spaces look
both barred and allowed, beside a hyphenated example. At 390 the page list falls under the article or results and search
has no visible submit; at 1440 the search page shows two search boxes.

## Scope

- The rule lists spaces and shows one title and its URL
- A Pages disclosure near the title below `lg`, and a submit beside the search field
- One search box on the search page

## Acceptance criteria

- [ ] The hint and the example agree with what the server accepts
- [ ] At 390 another page is one tap from the top
- [ ] Mock and real match in both themes
