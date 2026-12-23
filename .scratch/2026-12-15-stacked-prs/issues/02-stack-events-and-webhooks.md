# 02: Stack events and webhook actions

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Timeline and webhooks, UI U5)

## What to build

- Pull request event types `stacked` (on #N), `unstacked`, `base_changed` (from → to), `restacked` (old → new head,
  "approvals kept" flag) and `needs_restack` (reason), and a `StackService` helper that records an event and
  dispatches the matching `pull_request` webhook action in one call. Later tickets call it at each state change.
- Record `stacked` and `unstacked` from ticket 01's join and dissolve paths now.
- `base_changed` webhook payload carries `before` and `after` base names.
- Timeline rendering for all five on the Conversation tab, as U5 of the options mock.
- `docs/webhooks.md`: the new actions with a sample payload.

## Acceptance criteria

- [x] Joining records `stacked`; dissolving records `unstacked`; each dispatches its webhook (service tests)
- [x] Each of the five events renders as mocked (templ test)
- [x] `base_changed` payload has `before` and `after` (service test)

## Comments

Claude, 2026-12-22: the details of the five events are one JSON object, `model.StackEventDetail`, because a base change alone carries four
values.
