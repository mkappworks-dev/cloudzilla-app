package router_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAPILogin_AccountLockoutAfterRepeatedFailures(t *testing.T) {
	h, svc, db := newTestRouter(t)
	suffix := testutil.UniqueSuffix(t)
	const password = "throttle-login-password"
	userID, email := testutil.SeedUserWithPassword(t, db, suffix, password)
	t.Cleanup(func() { svc.LoginThrottle.Succeeded(context.Background(), service.PasswordLoginKey(email)) })

	for i := range service.LoginFreeFailures {
		if rr := postJSON(h, "/api/auth/login", map[string]string{"email": email, "password": "wrong"}); rr.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d, want 401", i+1, rr.Code)
		}
	}
	rr := postJSON(h, "/api/auth/login", map[string]string{"email": strings.ToUpper(email), "password": "wrong"})
	if rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("failure past the budget: %d (Retry-After %q), want 429", rr.Code, rr.Header().Get("Retry-After"))
	}
	if rr := postJSON(h, "/api/auth/login", map[string]string{"email": email, "password": password}); rr.Code != http.StatusTooManyRequests {
		t.Errorf("the right password while locked out: %d, want 429", rr.Code)
	}

	unknown := "nobody-" + suffix + "@example.test"
	t.Cleanup(func() { svc.LoginThrottle.Succeeded(context.Background(), service.PasswordLoginKey(unknown)) })
	for range service.LoginFreeFailures {
		postJSON(h, "/api/auth/login", map[string]string{"email": unknown, "password": "wrong"})
	}
	if rr := postJSON(h, "/api/auth/login", map[string]string{"email": unknown, "password": "wrong"}); rr.Code != http.StatusTooManyRequests {
		t.Errorf("an address with no account: %d, want the same 429, so lockouts don't reveal accounts", rr.Code)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`,
		model.AuditActionLoginThrottled, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Errorf("no %s audit entry for user %d", model.AuditActionLoginThrottled, userID)
	}
}
