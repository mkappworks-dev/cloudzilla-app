# Job graph on narrow screens

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): `actions-run`, `actions-run-failed-job`,
`actions-run-statuses` at 820 and 390.

## Problem

The run page lays its job stages side by side at every width. At 820 and 390 a stage is a few dozen pixels wide, so
`deploy` and the long `integration-with-a-rather-long-job-name-for-truncation` wrap one letter per line over about
1000px.

## Scope

- `actions_run.templ`: below `lg` the stages stack top to bottom at full width and the arrow between them points down;
  from `lg` up the graph is unchanged.
- `mockups/actions_run.html` builds the same graph.

## Acceptance criteria

- [x] At 390 and 820 every job name reads on one or two lines, stages stack with a down arrow
- [x] At 1440 the graph is unchanged
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** On run 6 of the throwaway server the long job name now wraps on two lines at 390 and one at 820
instead of one letter per line; the page at 1440 matches origin/main except the footer's build label.
