# Run page: job status words beside the icons

Created: 2026-12-14
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | XS | A11y +0.1 |

## Problem

Ticket 65 added visible Cancelled and Skipped words to the Actions run list and the checks list. The run page
still shows icons only: a skipped `deploy` job is a grey minus-in-circle with "0s" in the job sidebar and in the
dependency graph, and nothing on the page says Skipped (`actions-run`; both reviewers). The job sidebar and graph call
`components.RunStatusIcon` (`actions_run.templ:78`, `:139`) without `components.RunStatusWord`.

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- The run page's job sidebar and graph nodes add `RunStatusWord` for cancelled and skipped jobs, as the run list
  does.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
