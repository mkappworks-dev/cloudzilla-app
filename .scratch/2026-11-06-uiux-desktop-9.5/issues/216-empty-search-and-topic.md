# Empty topic and stop-word searches give no way forward

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 66; Claude shard 2 (finding 38) and shard 5 (20). States `topic`, `search-stop-words`, `code-search`.

## Problem

An empty topic keeps Sort and offers nothing else. "No results found for 'the'. Try different keywords or broaden your search." tells a one-word search to broaden.

## Scope

- Hide Sort over an empty list; link to Explore and other topics
- Explain the stop word ("'the' is too common to search on its own")

## Acceptance criteria

- [ ] Every empty search names a next step
- [ ] Mock and real match in both themes
