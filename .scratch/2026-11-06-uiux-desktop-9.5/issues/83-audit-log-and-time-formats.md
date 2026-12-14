# Audit log filters, sort icons and one time format

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/admin-and-auth-polish` | `.worktrees/fix+admin-and-auth-polish` | — | polish (wave 7 findings) | M | Content +0.2, A11y +0.1, Visual +0.1 |

## Problem

1. Sort headers use grey boxed glyphs on three columns while Users uses arrows; Filter is a white primary and Reset a borderless dark chip; the filter dates are dd.mm.yyyy while rows read "Dec 14, 2026 08:32 UTC" (`audit-log`, `admin-audit-log-filtered`; both).
2. The empty result doesn't say a date range is active and has no Reset in the card (`admin-audit-log-filter-empty`; both). Raw event names (`org.team.member_add`) and free-text action and target filters need machine knowledge (`audit-log`; Codex). "From" and "To" don't say the last day is included.
3. Times differ by screen: UTC in the audit log, "GMT+1" on commits, date-only on issues and discussions, relative and absolute mixed in one file-list column; the closed-issues list shows the creation time (`commits`, `tree`, `issues-closed`; Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Real sort icons and a bordered Reset; filter dates in the same format the rows use; "through" wording for the end date.
- The empty state names the active filters and offers Clear filters; action and target type are selects of known values with readable labels beside the code.
- One time format with the absolute time as a tooltip everywhere; closed lists show the closing time.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
