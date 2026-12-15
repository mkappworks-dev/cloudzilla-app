# Notification save

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- Migration (next number after 165; re-check after merging main): `saved_threads(user_id, repo_id, subject_kind,
  subject_id, created_at)`, unique on the first four, cascading with the user and the repo. Model, `NotificationStore`
  methods `SaveThreads` / `UnsaveThreads` (distinct threads of the caller's own ids; `subject_kind` NULL is skipped),
  wired in `Stores` and `Services`.
- `DeleteReadBefore` skips notifications whose thread is saved. Retention doc in `docs/configuration.md` says so.
- `ListThreadPage`, `CountThreads` and the nav counts take a typed filter in place of the `filter, reason` strings and
  learn `saved` (`is:saved` on any read state). `NotificationGroup` carries `Saved`.
- Routes `POST /api/notifications/save` and `/unsave` (HTMX-aware, same `?filter ?reason ?page` and `ids`/`all` rules as
  `done`); add to `docs/notifications.md`.
- UI per `mockups/notifications.html`: a Save star among the row actions (filled and always visible on a saved row,
  `aria-pressed`), a Save / Unsave button in the selection bar (Unsave only when every selected thread is saved), a
  **Saved** sidebar item with a count, and empty copy "No saved threads." Disabled with a reason on rows that name no
  thread.
- Keyboard: `s` toggles Save on the focused row; add to the shortcuts dialog.
- Standing mock: `notifications.html`, `COVERAGE.md`.

## Acceptance criteria

- [ ] Saving a thread keeps it through `DeleteReadBefore`; unsaving lets it expire; a later notification on a saved
      thread is saved too
- [ ] Save, Unsave and the bulk action ignore other users' ids and rows with no thread
- [ ] Saved view lists saved threads read or unread; counts match
- [ ] Row, bulk and keyboard paths all work with the HTMX swap and keep `q`/`page`
- [ ] Docs updated; standing mock updated; verified at 1440 in light and dark
