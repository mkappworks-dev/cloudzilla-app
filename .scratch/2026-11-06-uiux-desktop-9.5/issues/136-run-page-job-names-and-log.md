# Long job names truncate in the run page and the log has no failure marker

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-actions-and-refs` | `.worktrees/fix+wave-10-actions-and-refs` | — | polish (wave 10 findings) | S | Edge +0.1, Interaction +0.05 |

## Problem

`actions-run-failed-job`, `actions-run-log`: `integration-with-a-rather-long-job-name-for-truncation` is cut off in the sidebar and the graph, though the graph has width to spare (Claude, Codex). The log starts at line 3 with no marker for lines 1–2, the failing lines (`--- FAIL`, `FAIL`) are not highlighted, and the Timestamps toggle looks pressed in dark and not in light.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Wrap the job name in the sidebar and graph, with the full name in `title`.
- Mark lines that exit non-zero or start with FAIL/ERROR in the destructive colour, and show "lines 1–2 hidden" where the log is cut.
- The Timestamps toggle carries `aria-pressed` and the same look in both themes.

## Files

`internal/view/pages/actions_run.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (wave 10 fixes): done on `fix/wave-10-actions-and-refs`. Job names wrap in the sidebar and graph (the graph chip's
max width grew from 20rem to 32rem, so the long name fits on one line there). A log line that starts with `FAIL` or
`ERROR` (also after `--- `) or reports a non-zero exit status gets the destructive row and text colour, not only ANSI-red
lines. A Step whose first line is not 1 says "Lines 1–N are in earlier steps": line numbers run across the Job, so the
open failing Step started at line 3 with no explanation. The Timestamps toggle used `border-input`, which is a much
brighter border in dark and read as pressed; it now shares the Download log look and `aria-pressed` adds the fill and a
stronger border. Checked on a seeded throwaway server and in `mockups/actions_run.html`, light and dark at 1440.
