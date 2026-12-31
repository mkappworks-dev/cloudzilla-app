package router_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCodeStepRoutes_TurningTwoFactorOffAndOnAgain(t *testing.T) {
	e := newTOTPEnv(t)
	now := time.Now()
	e.svc.TOTP.WithClock(func() time.Time { return now })
	secret := testutil.TestTOTPSecret
	code := func() string { return testutil.TOTPCodeAt(t, secret, now) }
	send := func(action, code string) string {
		rr := e.post("/api/v1/user/totp/"+action, e.session, url.Values{"secret": {secret}, "code": {code}, "password": {totpTestPassword}}, false)
		wantStatus(t, rr, http.StatusSeeOther)
		return profileError(t, rr)
	}

	for range 2 {
		if got := send("enable", code()); got != "" || !e.enabled(t) {
			t.Fatalf("enable: profile_error = %q, enabled = %v", got, e.enabled(t))
		}
		if got := send("disable", code()); got != "reauth_code_used" || !e.enabled(t) {
			t.Fatalf("disable with the enrolment code: profile_error = %q, enabled = %v", got, e.enabled(t))
		}
		now = now.Add(testutil.TOTPPeriod)
		if got := send("disable", code()); got != "" || e.enabled(t) {
			t.Fatalf("disable with the next code: profile_error = %q, enabled = %v", got, e.enabled(t))
		}
		now = now.Add(testutil.TOTPPeriod)
	}
	if got := send("disable", code()); got != "totp_invalid_code" {
		t.Errorf("disable while off: profile_error = %q, want totp_invalid_code", got)
	}
}

func TestCodeStepRoutes_SignIn(t *testing.T) {
	e := newTOTPEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	now := time.Now()
	e.svc.TOTP.WithClock(func() time.Time { return now })
	signedIn := func(code string) bool {
		_, ok := cookieValue(e.verify(url.Values{"code": {code}}, e.pending(t)), "cz_token")
		return ok
	}

	code := testutil.TOTPCodeAt(t, testutil.TestTOTPSecret, now)
	if !signedIn(code) {
		t.Fatal("the current code did not start a session")
	}
	rr := e.verify(url.Values{"code": {code}}, e.pending(t))
	bodyHas(t, rr, "Each code works once. Wait for the next one")
	now = now.Add(testutil.TOTPPeriod)
	if !signedIn(testutil.TOTPCodeAt(t, testutil.TestTOTPSecret, now)) {
		t.Error("the next code did not start a session")
	}
}
