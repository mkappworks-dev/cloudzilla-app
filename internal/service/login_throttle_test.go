package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestLoginThrottle_LocksAfterFreeFailuresAndSuccessResets(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svcs := service.New(store.New(db), &config.Config{})
	key := service.PasswordLoginKey("Throttle-" + testutil.UniqueSuffix(t) + "@Example.test ")
	t.Cleanup(func() { svcs.LoginThrottle.Succeeded(ctx, key) })

	for i := range service.LoginFreeFailures {
		if err := svcs.LoginThrottle.Check(ctx, key); err != nil {
			t.Fatalf("attempt %d: Check = %v, want nil", i+1, err)
		}
		if trip, err := svcs.LoginThrottle.Failed(ctx, key); err != nil || trip != nil {
			t.Fatalf("failure %d: Failed = %+v, %v; want no lockout yet", i+1, trip, err)
		}
	}
	trip, err := svcs.LoginThrottle.Failed(ctx, key)
	if err != nil || trip == nil || trip.LockedFor != time.Minute {
		t.Fatalf("failure %d: Failed = %+v, %v; want a 1m lockout", service.LoginFreeFailures+1, trip, err)
	}
	var throttled *service.LoginThrottledError
	if err := svcs.LoginThrottle.Check(ctx, key); !errors.As(err, &throttled) || throttled.RetryAfter <= 0 {
		t.Fatalf("locked: Check = %v, want a LoginThrottledError", err)
	}
	if err := svcs.LoginThrottle.Check(ctx, service.PasswordLoginKey(key.Email)); !errors.As(err, &throttled) {
		t.Error("the identifier should be case- and space-insensitive")
	}

	testutil.Exec(t, db, `UPDATE login_failures SET locked_until = NOW() - interval '1 second' WHERE identifier = $1`, key.Identifier())
	if trip, err := svcs.LoginThrottle.Failed(ctx, key); err != nil || trip == nil || trip.LockedFor != 2*time.Minute {
		t.Fatalf("next failure: Failed = %+v, %v; want the lockout doubled to 2m", trip, err)
	}

	svcs.LoginThrottle.Succeeded(ctx, key)
	if err := svcs.LoginThrottle.Check(ctx, key); err != nil {
		t.Errorf("after a success: Check = %v, want nil", err)
	}
	if trip, err := svcs.LoginThrottle.Failed(ctx, key); err != nil || trip != nil {
		t.Errorf("after a success: Failed = %+v, %v; want the count restarted", trip, err)
	}
}

func TestLoginThrottle_FailuresDecayAfterAQuietHour(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	svcs := service.New(store.New(db), &config.Config{})
	key := service.LDAPLoginKey("decay" + testutil.UniqueSuffix(t))
	t.Cleanup(func() { svcs.LoginThrottle.Succeeded(ctx, key) })

	for range service.LoginFreeFailures {
		if _, err := svcs.LoginThrottle.Failed(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Exec(t, db, `UPDATE login_failures SET last_failed_at = NOW() - interval '61 minutes' WHERE identifier = $1`, key.Identifier())
	if trip, err := svcs.LoginThrottle.Failed(ctx, key); err != nil || trip != nil {
		t.Errorf("after a quiet hour: Failed = %+v, %v; want the count restarted", trip, err)
	}
}
