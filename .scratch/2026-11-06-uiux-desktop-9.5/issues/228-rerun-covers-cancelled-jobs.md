# "Re-run failed jobs" also re-runs cancelled jobs but does not say so

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 28; Claude shard 8 (9). States
`w15-actions-run-cancelled-job`.

## Problem

A cancelled job suggests re-running it, while the button reads "Re-run failed jobs". The button does cover cancelled
jobs (`RerunFailed` in `internal/view/viewmodels_actions.go`), but nothing says so.

## Scope

- Name what the button re-runs when cancelled jobs are among them ("Re-run failed and cancelled jobs")
- The job panel's advice names that button

## Acceptance criteria

- [ ] On a run with a cancelled job the button label covers it
- [ ] Mock and real match in both themes
