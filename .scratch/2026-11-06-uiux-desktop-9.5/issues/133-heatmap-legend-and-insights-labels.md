# Heatmap legends are cramped, and Pulse and Contributors labels mislead

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-dashboard-insights-search` | `.worktrees/fix+wave-10-dashboard-insights-search` | — | polish (wave 10 findings) | S | Visual +0.05, Content +0.05, A11y +0.05 |

## Problem

`home`, `profile`, `repo`: the legend labels ("0 1-2 3-5 6-9 10+") sit jammed under the swatches and nearly overlap "Less / More" (three Claude shards, Codex). `pulse`: "5w ago" starts the chart under a "last 30 days" heading, and a 0 for closed is still red and a 0 for merged purple. `contributors`: "peak 2 per week" wraps to two lines; the sparklines have no scale.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- One legend row: "Less" swatches "More" with the band values as tooltips or a single caption.
- Label the chart's real range, mute zero counts to the neutral colour, keep "peak N / week" on one line.

## Files

`internal/view/components/heatmap.templ`, `mini_chart.templ`, `sparkline.templ`, `pages/pulse.templ`, `pages/contributors.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): The heatmap legend is one row, "Less" swatches "More", with the band values as tooltips on the
swatches (the visually hidden table still carries the data). Pulse drops the "5w ago / now" axis for a caption that
names the real range ("last 5 weeks · peak N"), and a 0 count loses its red or purple accent. Contributors keeps
"peak N / week" on one line and draws a baseline under each sparkline and labels it "0–N / week", with the header saying the top is its own peak. Checked at
1440 in light and dark on a seeded throwaway server; `home`, `profile`, `repo`, `pulse` and `contributors` mocks match.
