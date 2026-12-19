# Run page: long job names, jobs listed twice, skipped counted as passed

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 2, 3 and 5; Claude shard 2 (findings 2, 6 and 7), shard 3 (1–3), shard 4 (1–3), shard 5 (31) and shard 7 (26). States `actions-run`, `actions-run-statuses`, `actions-run-failed-job`, `pull-checks`, `w14-log-viewer-next-match`.

## Problem

At 1440 the cancelled job `integration-with-a-rather-long-job-name-for-truncation` wraps a word per line in the left Jobs list and again in the graph node, and the same jobs appear in both. The pull request Checks card reads "3 of 5 jobs passed" when two succeeded, one failed, one was skipped and one cancelled: `internal/handler/pull_checks_runs.go` counts skipped as passed. A job with no stored output says "Re-run it to capture one", where "one" has no clear object.

## Scope

- Long job names truncate to one line with the full name on hover and for screen readers, in the list and the graph
- Keep one job navigator at 1440 (the graph or the list), not both
- The run summary counts passed, failed, skipped and cancelled separately
- The empty-log copy names what a re-run captures ("Re-run the job to capture its log")

## Acceptance criteria

- [ ] No job name wraps beyond one line at 1440
- [ ] The summary count matches the job rows for a run with a skipped job
- [ ] Mock and real match in both themes
