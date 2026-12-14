package handler_test

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newRouterWithSMTP(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost:8080"},
		Auth:   config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:    config.GitConfig{ReposRoot: t.TempDir()},
		SMTP:   config.SMTPConfig{Host: "smtp.invalid"},
	}
	h, err := router.New(service.New(store.New(db), cfg), cfg, fstest.MapFS{})
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	return h
}

func TestAdminUserPage_EmailPromisesFollowSMTP(t *testing.T) {
	db := testutil.OpenTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SeedUserWithPassword(t, db, sfx, "user-password")
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)
	path := "/admin/users/testpw_" + sfx

	for _, tc := range []struct {
		name string
		h    http.Handler
		want bool
	}{
		{"email off", newAPIRouter(t, db), false},
		{"email on", newRouterWithSMTP(t, db), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := adminRequest(t, tc.h, http.MethodGet, path, token, nil)
			body := rr.Body.String()
			if rr.Code != http.StatusOK || !strings.Contains(body, "Revoke tokens and keys") || !strings.Contains(body, "Password reset link") {
				t.Fatalf("user page: %d", rr.Code)
			}
			for _, promise := range []string{"They are emailed.", "The account is emailed a notice"} {
				if got := strings.Contains(body, promise); got != tc.want {
					t.Errorf("page contains %q = %v, want %v", promise, got, tc.want)
				}
			}
		})
	}
}
