# Run page: job status words beside the icons

Created: 2026-12-14
Category: bug
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- Add `@components.RunStatusWord(j.Status)` after the name in the job sidebar (`actions_run.templ:78`) and the graph
  node (`:139`). The word is `aria-hidden` (the icon carries the name), so nothing doubles for a screen reader. It sits
  before the `ml-auto` duration so a skipped job reads "deploy Skipped 0s"; check it truncates, not wraps, at the 260px
  sidebar (the name has `truncate`, the word is `shrink-0`).
- A component test for the page's job nav and graph rendering the word for a skipped and a cancelled job, none for a
  success.
- Mock: `mockups/actions_run.html` (sidebar and graph); the status-icon mock `actions_status_icons.html` is unchanged.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the run page's job sidebar and graph nodes render `RunStatusWord`, so a skipped or cancelled job reads "deploy Skipped 0s" and a passing job gets no word. The word is `shrink-0` so a long job name truncates first. `pages/actions_run_test.go` counts the word in the sidebar and the graph; `mockups/actions_run.html` builds it in both. Checked on the real run page (a skipped `deploy`) and the mock at 1440 in light and dark.
