# 01: Quota tests race the size measurement that `Create` starts

Created: 2026-12-23
Category: bug
Status: ready-for-agent

## Problem

`TestQuotaService_CheckStorageRefusesAtOrOverTheQuota` (`internal/service/quota_service_test.go`) fails now and then:

```text
quota_service_test.go:138: want a quota refusal, got <nil>
```

Line 138 is the check right after `setSize(repo.ID, 1000)`. The check at 999 bytes before it passed.

Seen twice on 2026-12-23: once in a full `go test ./...` with `TEST_DATABASE_DSN` set, on a branch that changed only
views and mocks (#469), and once in `go test ./internal/service -run TestQuotaService -count=5` against a private
Postgres 18 that nothing else used. Reproduced on `ca047329` with the test unchanged: 1 failure in 500 runs, same line.

## Cause (confirmed)

1. `RepoService.Create` ends with `s.quota.Recompute(r)` (`internal/service/repo_service_create.go:120`) and returns
   without waiting. `Recompute` measures the repository's directories in a goroutine and writes the result with
   `RepoStore.SetSize`.
2. The test's `setSize` updates the same `size_bytes` column directly.
3. When the goroutine's write lands between that `UPDATE` and `CheckStorage`, the made-up size is replaced by the real
   one, 41 bytes for an empty repository, and 41 is under the 1000-byte quota.

The 999-byte check can't catch it, because 41 bytes passes that check too. The last check, at 4000 bytes, can fail the
same way.

How it was confirmed, in a throwaway copy that logged both writes:

- With a random 0-6 ms delay before `SetSize` in `measure`, 21 of 1000 runs failed: 8 at the 1000-byte check, 13 at the
  4000-byte one.
- With the same delay and `quota.Wait()` at the start of the test's `setSize`, 0 of 1000 runs failed.

In the failing runs whose log was read, the 41-byte write came right after the test's `UPDATE`, before the failed check.

The two failures first reported left no such log. That they had this cause is inferred from the same line and message.

## Other tests

Forcing the measurement to land right after `setSize` (a 200 ms delay before `SetSize`, then `quota.Wait()` after the
`UPDATE`) showed which other tests in the file share the race:

- **`CapPushStopsAPackAtTheSpaceLeft`**: fails, 41 bytes used instead of 900.
- **`CapPushRefusesAnyPackWhenNothingIsLeftButNotADeleteOnlyPush`**: fails, the pack is let through.
- **`CapPushAcceptsAPackThatFits`**: races too, but passes either way, since the pack fits at 41 bytes as well as at 100.

Not affected:

- `BackfillMeasuresOnlyUnmeasuredRepos` already calls `quota.Wait()` before `setSize`.
- `RecomputeOfAMissingRepoStoresZero` inserts its row with `testutil.SeedRepo`, which starts no measurement.
- The tests that set `size_bytes` in `internal/ssh/quota_test.go`, `internal/handler/git_quota_test.go` and
  `internal/handler/web_write_quota_test.go` seed the row and the git directory without `Create` (read from the code,
  not run).

## Effect on real quota checks

This failure is test-only: it needs a `size_bytes` that doesn't match the disk, and the app only writes measured sizes.
From reading the code:

- After a push or web commit, a check can read the old size until the measurement finishes, so an owner can overshoot
  for that moment. `docs/configuration.md` states this ("Usage can lag a write by one measurement").
- `Recompute` runs one measurement per repository at a time and repeats it if another call arrives meanwhile, so within
  one server the last write reflects the last change.
- `Backfill` and `cz-admin gc` write sizes outside that per-repository job. In theory either could store an outdated
  size over a newer one, which would stay until the next change to the repository. Not reproduced, and out of scope.

## What to build

Make the tests wait for the measurement `Create` started before they set a size. `quotaEnv.setSize` calling
`e.quota.Wait()` before its `UPDATE` covers every test above in one place, and is the version that was tried. No change
to `QuotaService` or `RepoService` is needed.

## Acceptance criteria

- [ ] `setSize` can't be overwritten by a measurement started before it, for every test in `quota_service_test.go`
- [ ] No sleep, retry or polling is added, and no assertion is loosened
- [ ] With a temporary delay before `SetSize` in `QuotaService.measure` (not committed), `-run TestQuotaService` passes
- [ ] Without the delay, `go test ./internal/service -run TestQuotaService_CheckStorage -count=2000` passes against a
      real migrated database. At about 1 failure in 500 runs, a lower count proves little
- [ ] No production code changes
