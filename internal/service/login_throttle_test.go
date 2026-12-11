package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// fail claims an attempt for key and fails it, returning the lockout it started.
func fail(t *testing.T, svc *service.LoginThrottleService, key service.LoginKey) *service.LoginTrip {
	t.Helper()
	a, err := svc.Begin(context.Background(), key)
	if err != nil {
		t.Fatalf("Begin = %v, want an attempt", err)
	}
	return svc.Failed(context.Background(), a)
}

func TestLoginThrottle_LocksAfterFreeFailuresAndSuccessResets(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svc := service.New(store.New(db), &config.Config{}).LoginThrottle
	key := service.PasswordLoginKey("Throttle-" + testutil.UniqueSuffix(t) + "@Example.test ")
	t.Cleanup(func() { svc.Succeeded(ctx, key) })

	for i := range service.LoginFreeFailures {
		if trip := fail(t, svc, key); trip != nil {
			t.Fatalf("failure %d: trip %+v, want no lockout yet", i+1, trip)
		}
	}
	if trip := fail(t, svc, key); trip == nil || trip.LockedFor != time.Minute {
		t.Fatalf("failure %d: trip %+v, want a 1m lockout", service.LoginFreeFailures+1, trip)
	}
	var throttled *service.LoginThrottledError
	if _, err := svc.Begin(ctx, service.PasswordLoginKey(key.Email)); !errors.As(err, &throttled) || throttled.RetryAfter <= 0 {
		t.Fatalf("locked: Begin = %v, want a LoginThrottledError (the identifier ignores case and spaces)", err)
	}

	testutil.Exec(t, db, `UPDATE login_failures SET locked_until = NOW() - interval '1 second' WHERE identifier = $1`, key.Identifier())
	if trip := fail(t, svc, key); trip == nil || trip.LockedFor != 2*time.Minute {
		t.Fatalf("next failure: trip %+v, want the lockout doubled to 2m", trip)
	}

	svc.Succeeded(ctx, key)
	if trip := fail(t, svc, key); trip != nil {
		t.Errorf("after a success: trip %+v, want the count restarted", trip)
	}
}

func TestLoginThrottle_ConcurrentAttemptsCantOverrunTheBudget(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svc := service.New(store.New(db), &config.Config{}).LoginThrottle
	key := service.PasswordLoginKey("race-" + testutil.UniqueSuffix(t) + "@example.test")
	t.Cleanup(func() { svc.Succeeded(ctx, key) })

	const attempts = 40
	var mu sync.Mutex
	admitted := 0
	var wg sync.WaitGroup
	for range attempts {
		wg.Go(func() {
			if _, err := svc.Begin(ctx, key); err == nil {
				mu.Lock()
				admitted++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if admitted > service.LoginFreeFailures+1 {
		t.Errorf("%d of %d concurrent attempts got a password check, want at most %d", admitted, attempts, service.LoginFreeFailures+1)
	}
}

func TestLoginThrottle_FailuresDecayAfterAQuietHour(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svc := service.New(store.New(db), &config.Config{}).LoginThrottle
	key := service.LDAPLoginKey("decay" + testutil.UniqueSuffix(t))
	t.Cleanup(func() { svc.Succeeded(ctx, key) })

	for range service.LoginFreeFailures {
		fail(t, svc, key)
	}
	testutil.Exec(t, db, `UPDATE login_failures SET last_failed_at = NOW() - interval '61 minutes' WHERE identifier = $1`, key.Identifier())
	if trip := fail(t, svc, key); trip != nil {
		t.Errorf("after a quiet hour: trip %+v, want the count restarted", trip)
	}
}

func TestLoginThrottle_LDAPLockoutNamesNoLocalAccount(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svc := service.New(store.New(db), &config.Config{}).LoginThrottle
	suffix := testutil.UniqueSuffix(t)
	testutil.SeedUser(t, db, suffix)
	key := service.LDAPLoginKey("testuser_" + suffix)
	t.Cleanup(func() { svc.Succeeded(ctx, key) })

	var trip *service.LoginTrip
	for range service.LoginFreeFailures + 1 {
		trip = fail(t, svc, key)
	}
	if trip == nil || trip.User != nil {
		t.Errorf("trip = %+v, want a lockout with no account: an LDAP name needn't be the local user's", trip)
	}
}
