# Actions on phones: run age, durations and job names

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 78 and 79; Claude shard 2 (1), shard 3 (1, 2
and 4), shard 4 (36), shard 5 (34) and shard 8 (9). States `actions`, `actions-filters`, `actions-run`,
`actions-run-statuses`, `actions-run-failed-job`, `w15-actions-run-cancelled-job` at 390.

## Problem

Below `sm` a run row hides its duration and age (`hidden sm:flex` in `internal/view/pages/actions.templ`) and the job
list hides job durations (`hidden sm:inline` in `actions_run.templ`), so runs of one commit cannot be compared. The long
job name is cut in the picker, and the selected job puts its status icon on a line of its own above the name.

## Scope

- Run rows keep a compact duration and age on the meta line below `sm`
- Job rows keep their duration below `sm`; a long name may take a second line
- The job header keeps its icon on the first line of the name

## Acceptance criteria

- [ ] At 390 every finished run shows duration and age, and every finished job its duration
- [ ] Mock and real match in both themes
