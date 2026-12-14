# Secondary text size and placeholder contrast

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/controls-and-dark-surfaces` | `.worktrees/fix+controls-and-dark-surfaces` | — | polish (wave 7 findings) | S | A11y +0.2, Visual +0.1 |

## Problem

1. Timestamps, hashes, chart captions and palette hints are 10–12px, sometimes uppercase and monospaced (`blame`, `repo-commits`, `actions-run`, `contributors`, `audit-log`; both).
2. Placeholders ("https://example.com", "v1.0.0") are monospaced and nearly the weight of entered text in light mode, about 2.5:1 on Homepage URL (`repo-settings`, `org-settings`, `new-release`; Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Raise the minimum secondary text to 12px and reserve smaller sizes for decoration.
- A placeholder style distinct from values at 4.5:1 or better where it carries a hint.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
