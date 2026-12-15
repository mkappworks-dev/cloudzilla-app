# Log bar, failure jump, expand and collapse

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

The sticky log bar of mock layout A, and the controls that live on it.

- Under the Job header, a `sticky top-0` bar (opaque enough in both themes) holding the search group (ticket 05),
  **Jump to failure**, **Expand all**, **Collapse all** and Timestamps. Download log stays in the header. The bar is
  shown whenever the Job has Steps.
- **Jump to failure** is shown only on a Job whose status is failure. It targets the failure line of the spec's
  Decisions, computed on the server (`WorkflowLogService.FailureLine` or in the page handler) and shipped as a
  `data-failure-line` attribute; if it is outside the window it loads it as in ticket 01. It opens the Step, selects the
  line (ticket 07 when present) and scrolls it to the centre.
- Expand all / Collapse all open or close every Step `<details>`.
- A failed Job opens its failed Step on load, as now.
- Layout B stays in the mock; if the maintainer prefers it, build the failure banner and header toolbar instead.

## Acceptance criteria

- [x] Jump to failure lands on the first marked line of the first failed Step, or the Step's last line when none is
      marked; tests for the line choice
- [x] The bar stays visible while scrolling a 5,000-line Step and does not cover the anchor target
- [x] A running or successful Job shows no Jump to failure
- [x] Both themes at 1440; the bar wraps cleanly at 1024

## Comments

2026-12-15 (implemented): layout A. `#job` is `overflow-clip` instead of `overflow-hidden`, because `overflow-hidden` makes the card the scroll container and the bar would never stick. The failure line is found by reading the first failed Step in windows of 5,000 lines, once per page view of a failed Job.
