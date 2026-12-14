# Secondary text size and placeholder contrast

Created: 2026-12-14
Category: enhancement
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): every `text-[9px]`, `[10px]`, `[10.5px]`, `[11px]` and `[11.5px]` became `text-xs` (12px) in templates, mocks and `markdown-suggest.js`. Kept below 12px as decoration: the 14px notification dot, the 18px count pills, the 20px avatar initials and their fixed-size siblings. The base placeholder rule is `muted-foreground` (it was gray-400, about 2.5:1) in the sans face, so a monospaced field's example no longer reads as entered text. The SSO example placeholders (`placeholder:text-muted-foreground/55`) stay faint by design and are covered by their own test.
