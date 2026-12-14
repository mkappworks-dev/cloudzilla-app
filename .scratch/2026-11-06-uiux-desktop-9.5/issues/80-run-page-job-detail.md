# Run page: job detail, long names and durations

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/pr-and-run-page-polish` | `.worktrees/fix+pr-and-run-page-polish` | — | polish (wave 7 findings) | M | Interaction +0.1, Edge +0.1, Visual +0.1 |

## Problem

1. A failed job's detail shows only "Failed after 1m 00s": no steps, no output, no line saying output is unavailable (`actions-run`, `actions-run-viewport`; both reviewers).
2. A long job name truncates in the sidebar ("integration-wit…") and again in the graph ("integ…"), and the duration wraps onto two lines ("1m / 00s") next to the Cancelled word, though the graph has room (`actions-run-statuses`; both). Ticket 72's word made the row tighter.
3. The run header reads "… · — · finished 3 minutes ago": an empty segment leaves a stray dash.

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- The job detail lists the steps with their status and, when no log was stored, says so and what to do next (rerun, runner offline).
- Keep the duration on one line (`whitespace-nowrap`), let the name truncate with the full name in a `title`, and widen graph nodes to use the free width.
- Drop the empty segment in the run meta line.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): A finished job with no stored steps shows "No steps or output were stored for this job." with
a re-run / runner-online hint; a job with steps but no output keeps its step list under a one-line note. A job
cancelled before it started says so instead of "after —". The same empty-duration dash is gone from the run header
("cancelled 20 minutes ago") and the cancelled banner. Graph stages now share the card width (`sm:min-w-44 sm:max-w-80`)
instead of a fixed 11rem, so long names keep more of themselves; the sidebar is a fixed 260px column, so the name still
truncates there with the full name in a `title`. The mock gains a "No log stored" state.
