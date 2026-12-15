# Store the close reason on the issue

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- Migration (next free number after 165): `ALTER TABLE issues ADD COLUMN IF NOT EXISTS close_reason TEXT`, then backfill
  every closed issue from its latest `closed` event's `reason`, `completed` where that is NULL or there is no event.
- `model.Issue.CloseReason` (`db:"close_reason"`, `json:"close_reason,omitempty"`); every issue `SELECT` and scan in
  `internal/store/issue_store.go` reads it (`COALESCE(close_reason, '')`).
- `IssueEventStore.SetState` writes `issues.close_reason` in the same `UPDATE` that sets `state`: the event's reason,
  `completed` when it is empty and the state is closed, NULL on reopen. `IssueStore.UpdateState`, the path used when
  `events` is nil and by closing keywords, does the same.
- The `PATCH` response and the issue `GET` return `close_reason`; `docs/api-reference.md` documents it. Webhook issue
  payloads carry it because they serialise the model.
- `GLOSSARY.md`: add **Close reason** (why an issue was closed: `completed` or `not_planned`; a close with no reason
  is `completed`).

## Acceptance criteria

- [ ] Closing with `not_planned`, with `completed`, and with no reason stores `not_planned`, `completed`, `completed`;
      reopening clears it; tests in `internal/store` and `internal/handler`
- [ ] A closing keyword (merged PR, pushed commit) stores `completed`
- [ ] The migration backfill is checked on a database with closed issues that have, lack and have NULL-reason events
- [ ] `GET` and `PATCH` return `close_reason`; API doc and glossary updated
- [ ] `npm run fmt:check` passes
