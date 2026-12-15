# Log windows

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

The Job page stops being "the first 5,000 lines or nothing". It opens on a window and loads neighbours as HTML fragments.

- Route `GET /{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/log-window?from=<line>&dir=around|before|after`
  (`CanRead`, same `404` as the other log reads) in `internal/handler/actions_page_handler.go`, wired in
  `internal/router/router.go` next to the `/log` download. It renders 1,000 lines through `stepViews` and `runLogRows`
  (extract what the tail already does) and replies with the rows plus out-of-band swaps for the window note.
- The initial page window: the first 5,000 lines, unless the URL fragment names a line past it. The fragment is invisible
  to the server, so `actions_run.js` requests `around` for a `#L<n>` or `#L<a>-L<b>` that is not in the DOM, then opens
  its Step and scrolls.
- The window note under the Steps (mock states "Default" and "Far line"): "Showing lines 1–5,000 of 41,230" with Load
  more, Load earlier lines, Load later lines, Back to the first lines and Download the full log. It replaces the "first
  lines of a long log" paragraph (`j.More`).
- A Step whose range lies outside the window is listed with its name, status and duration and no rows; its body says
  which lines it holds and offers to load them.
- The live tail (`ActionsTail`) keeps appending while the window includes the end of the log, and stops appending
  otherwise.
- `ReadLog` reads only the chunks that overlap the window (`ChunksBetween` already does); add a service test.

## Acceptance criteria

- [x] `#L9204` on a 41,230-line log opens a window around it, opens its Step, highlights and scrolls to the row
- [x] Load earlier / later extend the window without losing the open Steps or the scroll position
- [x] A window starting mid-Step says "Lines 1–N are in earlier steps" correctly
- [x] A private repo, a soft-deleted repo and a viewer who cannot read all get the same `404`
- [x] An expired chunk ends a window early with the existing "no log" wording, not a 500
- [x] Tests: service window reads across chunk borders; handler `CanRead` / `404`
- [x] Checked on a seeded throwaway server with a 20,000-line log, light and dark at 1440

## Comments

2026-12-15 (implemented): the window route is `log-window` (`?start=&end=&dir=` or `?around=<line>`), rendering the `#job-log` body that `actions_run.js` swaps in, keeping the open Steps, and replacing the tail poll out of band so it only runs when the window reaches the end of the log. A Step outside the window says which lines it holds and offers to load them.

2026-12-15 (scroll): a window swap keeps the first row in view where it was (`loadWindow` measures it before the swap and scrolls by the difference); checked live, Load earlier moved it 1.5px.
