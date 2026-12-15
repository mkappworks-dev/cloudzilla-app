# Docs and standing mock

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 02, 03, 05, 06, 07

Spec: [../spec.md](../spec.md)

## What to build

- Fold the chosen layout into `mockups/actions_run.html` (log bar, window note, range highlight, timestamps column, the
  new ANSI samples), delete `mockups/actions_run_log_viewer.html`, and remove its `mockups/index.html` card and
  `mockups/COVERAGE.md` note. Check it with `make mockups` in light and dark at 1440.
- `docs/ci.md` "Reading a log": the window route, the search route, line ranges and the failure jump; `docs/storage.md`
  notes that a line's time is its chunk's `created_at`; `docs/api-reference.md` the `times` field and the search
  endpoint; `docs/htmx-patterns.md` only if a new pattern was introduced.
- Set the spec's `Status:` to `done` and tick every ticket.

## Acceptance criteria

- [x] The standing mock matches the shipped page in both themes
- [x] `npm run fmt:check` passes
- [x] No doc or mock still describes "the first lines of a long log" or a Step-only timestamp

## Comments

2026-12-15 (implemented): layout A folded into `mockups/actions_run.html` (bar, times, ranges, window note in the Log truncated state); the design mock is gone. Docs: `ci.md`, `storage.md`, `api-reference.md`.
