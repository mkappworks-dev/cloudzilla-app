# Long job names truncate in the run page and the log has no failure marker

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-actions-and-refs` | `.worktrees/fix+wave-10-actions-and-refs` | — | polish (wave 10 findings) | S | Edge +0.1, Interaction +0.05 |

## Problem

`actions-run-failed-job`, `actions-run-log`: `integration-with-a-rather-long-job-name-for-truncation` is cut off in the sidebar and the graph, though the graph has width to spare (Claude, Codex). The log starts at line 3 with no marker for lines 1–2, the failing lines (`--- FAIL`, `FAIL`) are not highlighted, and the Timestamps toggle looks pressed in dark and not in light.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- Wrap the job name in the sidebar and graph, with the full name in `title`.
- Mark lines that exit non-zero or start with FAIL/ERROR in the destructive colour, and show "lines 1–2 hidden" where the log is cut.
- The Timestamps toggle carries `aria-pressed` and the same look in both themes.

## Files

`internal/view/pages/actions_run.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
