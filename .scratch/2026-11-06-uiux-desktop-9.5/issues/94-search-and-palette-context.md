# Search, code search and the command palette

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/counts-labels-and-legends` | `.worktrees/fix+counts-labels-and-legends` | — | polish (wave 7 findings) | S | IA +0.1, Content +0.1 |

## Problem

1. Code search shows a path and a snippet with no line numbers; the language filter is a free-text box (`code-search`; both). The search forms don't say what scope or syntax is supported (`search`).
2. Command palette recents omit the repository, so "#25" is ambiguous, and entries are duplicated between recent and results (`command-palette`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Numbered context lines and a clear file path for each hit; language choices instead of free text; one line of supported syntax.
- Owner and repository as secondary text in palette rows, with deduplication.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
