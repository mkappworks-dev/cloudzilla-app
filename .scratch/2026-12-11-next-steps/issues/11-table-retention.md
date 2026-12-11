# 11: Retain webhook deliveries and read notifications for a bounded time

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- No `DELETE FROM` for `webhook_deliveries`, `notifications` or `events` in `internal/store/`
- `webhook_deliveries` stores the full payload (`011_create_webhooks.sql:13-22`) but the UI reads only the newest 50 per hook (`webhook_store.go:132,216`)

## User impact

Busy repos grow these tables forever, and backups and restores grow with them.

## What to build

- [x] Daily sweep with config keys for delivery and read-notification retention
- [x] `docs/configuration.md` documents the keys and states that `audit_log` is kept on purpose (or adds a key for it)

## Comments

**Claude, 2026-12-11:** Keys are `retention.webhook_deliveries` (30 days) and `retention.read_notifications` (90 days);
`0` keeps rows forever. Notifications have no `read_at`, so age counts from creation. `audit_log` and `events` are
documented as kept on purpose. Migration 154 indexes both sweeps.
