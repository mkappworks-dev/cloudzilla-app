package handler_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const testJWTSecret = "test-handler-secret-32bytes-min!"
const testCookieName = "cz_token_test"

func newAuthHandler(db *sql.DB) *handler.Handler {
	stores := &store.Stores{
		User:        store.NewUserStore(db),
		SiteSetting: store.NewSiteSettingStore(db),
		AuditLog:    store.NewAuditLogStore(db),
	}
	cfg := &config.Config{
		Auth: config.AuthConfig{
			JWTSecret:  testJWTSecret,
			JWTExpiry:  24 * time.Hour,
			CookieName: testCookieName,
		},
	}
	totp := service.NewTOTPService(stores.User)
	reauth := service.NewReauthService(stores.User, totp)
	svc := &service.Services{
		User:        service.NewUserService(stores.User, cfg.Auth),
		SiteSetting: service.NewSiteSettingService(stores.SiteSetting, stores.User),
		AuditLog:    service.NewAuditService(stores.AuditLog),
		Signup:      service.NewSignupService(store.NewSignupTokenStore(db), stores.User, service.NewEmailService(config.SMTPConfig{}), ""),
		TOTP:        totp,
		Reauth:      reauth,
		Passkey:     service.NewPasskeyService(store.NewPasskeyStore(db), stores.User, service.NewAuditService(stores.AuditLog), ""),
		// Dead-link pages ask it who can help.
		PasswordReset: service.NewPasswordResetService(store.NewPasswordResetStore(db), stores.User, reauth, service.NewEmailService(config.SMTPConfig{}), ""),
	}
	return handler.New(svc, cfg)
}

func loginBody(email, password string) *bytes.Buffer {
	b, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return bytes.NewBuffer(b)
}

func TestLogin_ValidCredentials_200AndCookie(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	_, email := testutil.SeedUserWithPassword(t, db, suffix, "correctpassword")

	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", loginBody(email, "correctpassword"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.Login(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}

	cookies := rr.Result().Cookies()
	var found bool
	for _, c := range cookies {
		if c.Name == testCookieName {
			found = true
			if !c.HttpOnly {
				t.Error("cookie must be HttpOnly")
			}
			if c.Value == "" {
				t.Error("cookie value must not be empty")
			}
		}
	}
	if !found {
		t.Errorf("expected cookie %q to be set", testCookieName)
	}

	var body map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["token"] == "" || body["token"] == nil {
		t.Error("response must contain token")
	}
	if body["user"] == nil {
		t.Error("response must contain user")
	}
}

func TestLogin_InvalidPassword_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	_, email := testutil.SeedUserWithPassword(t, db, suffix, "correctpassword")

	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", loginBody(email, "wrongpassword"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.Login(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

// Same response as a wrong password, to prevent email enumeration.
func TestLogin_UnknownEmail_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		loginBody("nobody@test.invalid", "anypassword"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.Login(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestLogin_BadJSON_400(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		strings.NewReader("not json"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.Login(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
}

func TestLogout_ClearsCookie(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: testCookieName, Value: "sometoken"})
	rr := httptest.NewRecorder()
	h.Logout(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Errorf("want 204, got %d", rr.Code)
	}

	var found bool
	for _, c := range rr.Result().Cookies() {
		if c.Name == testCookieName {
			found = true
			if c.MaxAge >= 0 {
				t.Errorf("logout cookie MaxAge must be negative to clear, got %d", c.MaxAge)
			}
		}
	}
	if !found {
		t.Errorf("expected cookie %q in logout response", testCookieName)
	}
}

func assertAuthCookieCleared(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == testCookieName && c.MaxAge < 0 {
			return
		}
	}
	t.Error("auth cookie not cleared")
}

// A 204 would leave the browser on a page that still looks signed in.
func TestLogout_BrowserFormRedirectsHome(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader("csrf_token=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: testCookieName, Value: "sometoken"})
	rr := httptest.NewRecorder()
	h.Logout(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want %q", loc, "/")
	}
	assertAuthCookieCleared(t, rr)
}

func TestLogout_HTMXFormPostGetsHXRedirect(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: testCookieName, Value: "sometoken"})
	rr := httptest.NewRecorder()
	h.Logout(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("want 204, got %d", rr.Code)
	}
	if got := rr.Header().Get("HX-Redirect"); got != "/" {
		t.Errorf("HX-Redirect = %q, want %q", got, "/")
	}
	if loc := rr.Header().Get("Location"); loc != "" {
		t.Errorf("Location = %q, want none", loc)
	}
	assertAuthCookieCleared(t, rr)
}

func TestLogout_FormPostThroughCSRF(t *testing.T) {
	db := testutil.OpenTestDB(t)
	r := chi.NewRouter()
	r.Use(middleware.CSRF(false))
	r.Post("/api/v1/auth/logout", newAuthHandler(db).Logout)

	pageLoad := httptest.NewRecorder()
	r.ServeHTTP(pageLoad, httptest.NewRequest(http.MethodGet, "/", nil))
	var csrfToken string
	for _, c := range pageLoad.Result().Cookies() {
		if c.Name == "csrf_token" {
			csrfToken = c.Value
		}
	}
	if csrfToken == "" {
		t.Fatal("no csrf_token cookie issued")
	}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: csrfToken})
		req.AddCookie(&http.Cookie{Name: testCookieName, Value: "sometoken"})
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		return rr
	}

	t.Run("valid token", func(t *testing.T) {
		rr := post("csrf_token=" + csrfToken)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("want 303, got %d: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/" {
			t.Errorf("Location = %q, want %q", loc, "/")
		}
		assertAuthCookieCleared(t, rr)
	})

	t.Run("missing token", func(t *testing.T) {
		rr := post("")
		if rr.Code != http.StatusForbidden {
			t.Fatalf("want 403, got %d", rr.Code)
		}
		for _, c := range rr.Result().Cookies() {
			if c.Name == testCookieName {
				t.Errorf("rejected request still touched the auth cookie: %+v", c)
			}
		}
	})
}

func TestLogout_NoExistingCookie_204(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAuthHandler(db)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	rr := httptest.NewRecorder()
	h.Logout(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Errorf("want 204, got %d", rr.Code)
	}
}
