# Per-line timestamps

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

The Timestamps toggle (ticket 136) shows a time on every line, not only on each Step header.

- `model.WorkflowLogPage` gains the receive time of each line (`workflow_log_chunks.created_at` of the chunk that holds
  it); `ReadLog` fills it, so the page, the window route and the tail all carry it. No migration, no runner change.
- `view.LogLine` gains `Time`; `runLogRows` renders a fixed-width `HH:MM:SS` cell (`data-ts`, hidden until the toggle is
  on, in the viewer's local zone as the Step times already are). A line with the same time as the one above is dimmed
  (`text-muted-foreground/40`), as in the mock state "Timestamps".
- The toggle's state survives a window load or a tail poll (new rows inherit it).
- A log whose chunks have expired has no times; the cell is omitted, the toggle still works on Step headers.
- The JSON `/logs` endpoint gains an optional `times` array, parallel to `lines`, in RFC 3339.

## Acceptance criteria

- [x] Every rendered line has a time when its chunk exists; lines of one chunk share it
- [x] The toggle shows and hides all cells at once, in light and dark, with `aria-pressed`
- [x] Rows appended by the tail or a window load follow the toggle
- [x] JSON `times` documented in `docs/api-reference.md` (done in ticket 08 if this lands first)
- [x] Tests: `ReadLog` times across two chunks; view test for the dimmed repeat

## Comments

2026-12-15 (implemented): `WorkflowLogPage.Times` (JSON `times`) carries each line's chunk `created_at`. The Timestamps toggle is a `data-ts` attribute on `#job`, so rows from a window load or the tail follow it with no script.
