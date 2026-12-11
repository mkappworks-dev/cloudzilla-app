# 10: Fix the trash purge, digest and shutdown background jobs

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: bug · Effort: S · Evidence: verified in code

## Evidence

- `cmd/server/main.go:162-178` runs `Repo.PurgeExpired` only on a 24 h ticker, so a server restarted daily never purges
- `main.go:248-283` every instance sends the 08:00 UTC digest, with no lease or last-sent marker, and ignores errors from `ListUsersForDigest` and `Email.Send`
- Shutdown cancels `workerCtx` (`main.go:212-245`) but never waits for workers before `database.Close()`

## User impact

Soft-deleted repos and their quota are never reclaimed on daily-redeploy installs. Multi-instance installs send N digests. SMTP failures are invisible.

## What to build

- [x] Purge runs shortly after start, then daily, as a `concurrency.Go` worker
- [x] Digest takes an advisory lock or records `last_digest_at` per user, and logs and counts failures
- [x] `concurrency.Go` tracks workers and shutdown waits for them with a timeout

## Comments

**Claude, 2026-12-11:** The digest records a per-user `last_digest_at` claim (migration 153) rather than an advisory
lock, so a second instance that fires late still skips users already sent. The claim precedes the send: a failed send
loses that slot's digest instead of risking a duplicate. Failures log at `ERROR` and count in
`cloudzilla_email_digests_total{result="error"}`. Shutdown waits up to 15 s for `concurrency.Go` work.
