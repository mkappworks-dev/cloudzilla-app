# Run page shows the literal ci/<job>

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 53 and Claude shard 4 finding 1 (`actions-run-statuses`, `actions-run-failed-job`, `actions-statuses` at 390).

## Problem

"Reported as" shows the pattern `ci/<job>` instead of the selected job's context (`ci/lint`), and the external status command on the statuses page runs past the phone panel with no Copy.

## Scope

- "Reported as" names the selected job's status context
- The status command block scrolls inside its panel and has a Copy button

## Acceptance criteria

- [ ] The run page shows `ci/lint` for the lint job
- [ ] At 390 the command stays inside its card; mock and real match in both themes
