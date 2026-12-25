package middleware_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// sql.Open does not dial, so CountAccounts fails at query time and IsSetupComplete returns false without a
// real database.
func newIncompleteSetupService() *service.SiteSettingService {
	db, _ := sql.Open("pgx", "postgres://localhost:1/nonexistent?connect_timeout=1")
	return service.NewSiteSettingService(
		store.NewSiteSettingStore(db),
		store.NewUserStore(db),
	)
}

func setupHandler() http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func applySetup(svc *service.SiteSettingService, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rr := httptest.NewRecorder()
	middleware.RequireSetup(svc)(setupHandler()).ServeHTTP(rr, req)
	return rr
}

// Blocking /setup itself would be a redirect loop.
func TestRequireSetup_AllowsSetupPath(t *testing.T) {
	svc := newIncompleteSetupService()
	rr := applySetup(svc, "/setup")
	if rr.Code != http.StatusOK {
		t.Errorf("/setup: want 200, got %d", rr.Code)
	}
}

// CSS and JS must load on the setup page itself.
func TestRequireSetup_AllowsStaticPrefix(t *testing.T) {
	svc := newIncompleteSetupService()
	for _, path := range []string{"/static/main.css", "/static/htmx.min.js", "/static/"} {
		rr := applySetup(svc, path)
		if rr.Code != http.StatusOK {
			t.Errorf("%s: want 200, got %d", path, rr.Code)
		}
	}
}

// Pre-seeded invite links must stay usable during first-run bootstrap.
func TestRequireSetup_AllowsInvitePrefix(t *testing.T) {
	svc := newIncompleteSetupService()
	rr := applySetup(svc, "/invite/abc123")
	if rr.Code != http.StatusOK {
		t.Errorf("/invite/abc123: want 200, got %d", rr.Code)
	}
}

func TestRequireSetup_AllowsHTMX(t *testing.T) {
	svc := newIncompleteSetupService()
	rr := applySetup(svc, "/htmx.min.js")
	if rr.Code != http.StatusOK {
		t.Errorf("/htmx.min.js: want 200, got %d", rr.Code)
	}
}

// The layout loads /alpine.min.js on the setup page too.
func TestRequireSetup_AllowsAlpine(t *testing.T) {
	svc := newIncompleteSetupService()
	rr := applySetup(svc, "/alpine.min.js")
	if rr.Code != http.StatusOK {
		t.Errorf("/alpine.min.js: want 200, got %d", rr.Code)
	}
}

func TestRequireSetup_RedirectsNonAllowlisted(t *testing.T) {
	svc := newIncompleteSetupService()
	paths := []string{"/", "/login", "/api/v1/repos", "/user/settings", "/explore"}
	for _, path := range paths {
		rr := applySetup(svc, path)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("%s: want 303 redirect, got %d", path, rr.Code)
		}
		if loc := rr.Header().Get("Location"); loc != "/setup" {
			t.Errorf("%s: want Location=/setup, got %q", path, loc)
		}
	}
}
