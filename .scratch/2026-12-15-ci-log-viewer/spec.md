# CI log viewer

Created: 2026-12-15
Category: enhancement
Status: done

Parent: feature gap 2 of the wave 10 re-score ([audit](../2026-11-06-uiux-desktop-9.5/audit.md), "Feature gaps"). Builds on
tickets [80](../2026-11-06-uiux-desktop-9.5/issues/80-run-page-job-detail.md) and
[136](../2026-11-06-uiux-desktop-9.5/issues/136-run-page-job-names-and-log.md). Design input:
[mockups/actions_run_log_viewer.html](../../mockups/actions_run_log_viewer.html) (layouts A and B, five states). Docs to
read first: [ci](../../docs/ci.md), [storage](../../docs/storage.md), [htmx-patterns](../../docs/htmx-patterns.md).
Vocabulary: Run, Job, Step in [GLOSSARY.md](../../GLOSSARY.md).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/ci-log-viewer` | `.worktrees/feat+ci-log-viewer` | `feat(ci): log viewer with whole-log search, line ranges, timestamps and failure jump` |

One PR for every ticket below. Each ticket is one or more commits; tick its criteria and set `Status: done` in the
commit that finishes it. The design decisions were settled with the maintainer on 2026-12-15 and are listed under
Decisions.

## Problem Statement

The Job page already lists Steps, has a search box, a Timestamps toggle and `#L<n>` anchors, but each stops short of
what someone reading a failed build needs:

- The page renders the first 5,000 lines of a Job's log (`service.MaxLogLineLimit`). Search only marks text already in
  the DOM, so a hit on line 9,000 of a 41,230-line log reads as "0 matches". A `#L9204` link opens nothing.
- Timestamps show only each Step's start time; a 4-minute `go test` Step has one time, so nobody can tell where it
  stalled.
- A line link covers one line. Sharing a stack trace means quoting line numbers in prose.
- Colour handles 8 foreground hues and bold; background colours, underline, dim, 256-colour codes and the `\r` of a
  progress bar come out as noise or are dropped.
- Nothing takes the reader to the failure: on a Job with 12 Steps they scan for the red icon, then scroll through the
  Step to find the `--- FAIL` line.

## Solution

The Job's log becomes a window onto the stored chunks. The page opens on the first 5,000 lines (or on the window around
the line in `#L…`, or the failure), and "Load earlier" / "Load later" fetch the neighbouring 1,000 as HTML fragments.
Search runs on the server over the whole log and returns line numbers; the viewer steps through them, loading the
window around a hit that is not on the page.

A **log bar** (layout A in the mock) sits under the Job header, sticky while the Steps scroll: search with `n of m`,
previous and next, match case, **Jump to failure**, **Expand all** / **Collapse all**, and Timestamps. Download stays in
the header.

Timestamps show a time on every line, taken from the time the server received the line's chunk. Lines of one chunk
share a time; repeats are dimmed. Line numbers can be shift-clicked into a range (`#L10-L25`), highlighted, and a
"Copy link" button appears on the range. ANSI colour gains background colours, underline, dim, italic, 256-colour
mapped onto the app's tokens, and `\r` overwrites for progress bars.

## User Stories

1. As a reader of a failed Job, I want to jump to the failing line, so that I don't scan every Step.
2. As a reader, I want Jump to failure to open the right Step even when the line is past the first 5,000, so that long
   logs work.
3. As a reader, I want to search the whole log, so that a hit deep in a long log isn't missed.
4. As a reader, I want "3 of 11" and previous/next, so that I can step through the hits.
5. As a reader, I want a hit on a line that isn't on the page to load it, so that I never read "no match" wrongly.
6. As a reader, I want a case-sensitive option, so that `ERR` doesn't match `terrible`.
7. As a reader, I want a time beside every line, so that I can see where a Step stalled.
8. As a reader, I want repeated times dimmed, so that the real time changes stand out.
9. As a reader, I want to select a range of lines and copy its link, so that I can point a reviewer at a stack trace.
10. As a recipient of `#L10-L25`, I want the Step opened and the range highlighted and scrolled into view.
11. As a reader, I want a `#L9204` link to work on a long log, so that shared links never dead-end.
12. As a reader, I want Expand all and Collapse all, so that I can read the whole log or fold it.
13. As a reader, I want the log bar to stay in view while I scroll a long Step, so that search and Jump to failure are
    always at hand.
14. As a reader, I want colour, underline, dim and background codes shown, so that tool output reads as its author meant.
15. As a reader, I want a progress bar that rewrites a line with `\r` to show its last state, so that it isn't 400 lines.
16. As a reader of a running Job, I want the tail to keep working beside search and the timestamps toggle.
17. As an integrator, I want a JSON search endpoint beside `/logs`, so that tooling can find lines too.

## Decisions

- **Timestamps (maintainer, 2026-12-15): server stamps chunks.** No runner or protocol change. A line's time is its
  chunk's `workflow_log_chunks.created_at`, about 1 s accurate (the runner posts every second). Logs whose chunks have
  expired show no times. The runner is not changed.
- **Search (maintainer): whole log, on the server.** A new endpoint reads the chunk objects and returns line numbers
  and snippets. It is bounded by `ci.max_log_bytes` (20 MiB), by a hit cap (1,000), and by the same `CanRead` rules and
  `404` as the other log reads.
- **Grouping (maintainer): Steps only.** No `::group::` syntax; the Step stays the only group. Expand all and Collapse
  all are added. ADR 0004's Workflow subset is unchanged.
- **Line links (maintainer): ranges and a copy button**, and anchors outside the first window load their window.
- **Layout (this spec, from the mock): A, the log bar.** B (everything in the header plus a failure banner) is kept in
  the mock for the maintainer to flip; if B is chosen, ticket 06 builds the banner instead of the bar and nothing else
  changes.
- **Failure line.** The first line, in the first failed Step, that the viewer already marks as an error (ticket 136's
  `FAIL`/`ERROR`/non-zero-exit/ANSI-red rule); if the Step has none, its last line. It is computed on the server so it
  works past the first window.
- **Windows.** 1,000 lines per fragment, at most `service.MaxLogLineLimit`. Line numbers keep running across the Job.
- **ANSI.** Only SGR is interpreted; every other escape is still dropped. 256-colour and 24-bit colours map to the
  nearest of the existing token classes (no arbitrary colours: Tailwind scans templ files only). `\r` inside a line
  keeps the text after the last `\r`.

## Out of scope

- `::group::` / `::endgroup::` and other workflow commands.
- Regex search, search across Jobs or Runs.
- Per-line times from the runner; changing the chunk or runner protocol.
- Raising `ci.max_log_bytes` or the retention.
- Live search results on a running Job (a poll re-runs the search on the next input only).

## Tickets

| # | Ticket | Blocked by |
| --- | --- | --- |
| 01 | [Log windows](issues/01-log-windows.md) | — |
| 02 | [Per-line timestamps](issues/02-line-timestamps.md) | 01 |
| 03 | [ANSI rendering](issues/03-ansi-rendering.md) | — |
| 04 | [Whole-log search endpoint](issues/04-log-search-endpoint.md) | — |
| 05 | [Search UI](issues/05-search-ui.md) | 01, 04 |
| 06 | [Log bar, failure jump, expand and collapse](issues/06-log-bar-and-failure-jump.md) | 01 |
| 07 | [Line ranges and copy link](issues/07-line-ranges.md) | 01 |
| 08 | [Docs and standing mock](issues/08-docs-and-mock.md) | 02, 03, 05, 06, 07 |

## Testing

Service tests with the in-memory storage backend and a fake chunk series (windows across chunk borders, expired chunks,
search cap, case folding, failure line). Handler tests for each new route's `CanRead` / `404` behaviour, and a
Playwright-style live check on a seeded throwaway server with a 20,000-line log, in light and dark at 1440.

## Comments

2026-12-15 (implemented): all eight tickets on `feat/ci-log-viewer`. Checked live on a seeded throwaway server with a 20,000-line log, light and dark at 1440 (and the bar at 1024): jump to failure, windows, search past the window, ranges, copy link, timestamps, expand and collapse, keyboard.
