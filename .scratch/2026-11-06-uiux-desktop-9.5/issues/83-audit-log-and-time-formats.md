# Audit log filters, sort icons and one time format

Created: 2026-12-14
Category: enhancement
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): `SortHeader` draws SVG chevrons (Users and the audit log share it). Reset is an outline button;
From and To use the calendar field, which reads "Dec 14, 2026" like the rows, and To is labelled "Through (UTC, day
included)". Action and target type are selects fed by `model.AuditActions` and `model.AuditTargetTypes` (label plus the
code in the option); a test fails when a new `AuditAction*` or `AuditTarget*` constant has no label, and a bookmarked
value outside the list stays selected. Rows show the label with the code beneath. An empty filtered result lists the
active filters and offers Clear filters.

Time: the audit log stays fixed UTC on purpose, so its rows line up with its UTC date filters; the column says
"Time (UTC)" and every `<time>` there carries the ISO instant as a tooltip. Elsewhere `local-time.js` now sets the UTC
tooltip on every `<time datetime>` (it skipped elements it left alone). Issue rows gained `<time datetime>` and a verb
("opened", "closed", "updated"), and closed lists show `ClosedAt`. The file list and its latest-commit bar use the new
`timefmt.Ago` (weeks, months, years, never a date), so the column no longer mixes "3 days ago" with "Dec 5, 2026". The
commits page keeps the viewer's zone, which is the "GMT+1" the finding saw; the tooltip shows the UTC instant.
