# List qualifiers and the list pattern doc

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `internal/listquery`: add `ready` and `saved` to the valid `is:` states; add keys `ci` (`passing|failing|pending`) and
  `reason` (`mention|review_requested|assigned|subscribed`). Parse, `String()` (canonical position after `review:`),
  `With`/`Without`/`Has` and the legacy-param paths handle them. An invalid value stays free text, as now.
- `GLOSSARY.md`: add **Ready (pull request)** (open and not a draft) and **Saved thread** (a notification thread the
  user starred; exempt from the read-notification sweep), and extend **Qualifier** to the notification inbox.
- `docs/list-pattern.md`: write the three-part pattern from the spec (filter, act per row, select many) with the
  concrete pieces to reuse (`ListFilterBar`, `listquery`, the `hx-post` + `#…-view` swap of `NotificationsInbox`,
  `BulkSelect` and the inbox bar's copy and keyboard rules), and a short "adding a list" checklist. Link it from
  `CLAUDE.md`'s subsystem docs and from `docs/htmx-patterns.md`.

## Acceptance criteria

- [ ] `listquery` round-trips `is:ready`, `is:saved`, `ci:failing`, `reason:mention`; bad values stay text; tests added
- [ ] No handler reads a `q` except through `listquery`
- [ ] Glossary terms added; `docs/list-pattern.md` exists and is linked from `CLAUDE.md`
- [ ] `npm run fmt:check` passes
