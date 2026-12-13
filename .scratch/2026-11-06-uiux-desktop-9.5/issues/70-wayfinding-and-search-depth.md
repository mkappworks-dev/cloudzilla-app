# Wayfinding gaps and thin search results

Created: 2026-12-13
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| — | — | — | polish (wave 5 findings) | M | IA +0.2, Features +0.1 |

## Problem

What keeps IA at 8.25 (Claude) and 9.0 (Codex):

1. Repository transfers aren't reachable from the account tabs; the Repositories tab highlights on `/repos/transfers` by
   coincidence (`repo-transfers`).
2. Package storage usage sits under Profile in account and org settings, with no packages destination in the settings
   sidebar (`settings`, `org-settings-admin`; Codex).
3. Search: empty results offer no suggestions or filters; code search shows one matching line without line numbers or
   context; the Activity tab count doesn't match the feed (`search-empty`, `search-code`, `search`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

To be settled at triage: likely a spec, since search depth is its own piece of work. Items 1 and 2 are small and can
ride in a polish PR.

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
