package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSRF(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	csrf := CSRF(false)(okHandler)

	t.Run("GET requests pass through", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET returned %d, want 200", rec.Code)
		}
	})

	t.Run("the registry passes without a token or a cookie", func(t *testing.T) {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			rec := httptest.NewRecorder()
			csrf.ServeHTTP(rec, httptest.NewRequest(method, "/v2/o/img/blobs/uploads/", nil))
			if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
				t.Errorf("%s /v2: got %d with %d cookies, want 200 and none", method, rec.Code, len(rec.Result().Cookies()))
			}
		}
	})

	t.Run("a one-click unsubscribe POST passes without a token", func(t *testing.T) {
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, httptest.NewRequest("POST", "/notifications/unsubscribe/abc.def", strings.NewReader("List-Unsubscribe=One-Click")))
		if rec.Code != http.StatusOK {
			t.Errorf("got %d, want 200", rec.Code)
		}
		rec = httptest.NewRecorder()
		csrf.ServeHTTP(rec, httptest.NewRequest("POST", "/notifications/done", nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("another /notifications POST got %d, want 403", rec.Code)
		}
	})

	t.Run("POST without token returns 403", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/foo", nil)
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("POST without token returned %d, want 403", rec.Code)
		}
	})

	t.Run("POST with matching header token succeeds", func(t *testing.T) {
		// First, do a GET to get the cookie
		getReq := httptest.NewRequest("GET", "/", nil)
		getRec := httptest.NewRecorder()
		csrf.ServeHTTP(getRec, getReq)

		cookies := getRec.Result().Cookies()
		var csrfToken string
		for _, c := range cookies {
			if c.Name == "csrf_token" {
				csrfToken = c.Value
				break
			}
		}
		if csrfToken == "" {
			t.Fatal("no csrf_token cookie set")
		}

		// Now POST with the token
		postReq := httptest.NewRequest("POST", "/api/foo", nil)
		postReq.AddCookie(&http.Cookie{Name: "csrf_token", Value: csrfToken})
		postReq.Header.Set("X-CSRF-Token", csrfToken)
		postRec := httptest.NewRecorder()
		csrf.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusOK {
			t.Errorf("POST with valid token returned %d, want 200", postRec.Code)
		}
	})

	t.Run("POST with matching form field succeeds", func(t *testing.T) {
		getReq := httptest.NewRequest("GET", "/", nil)
		getRec := httptest.NewRecorder()
		csrf.ServeHTTP(getRec, getReq)

		var csrfToken string
		for _, c := range getRec.Result().Cookies() {
			if c.Name == "csrf_token" {
				csrfToken = c.Value
				break
			}
		}

		postReq := httptest.NewRequest("POST", "/api/foo", strings.NewReader("csrf_token="+csrfToken))
		postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		postReq.AddCookie(&http.Cookie{Name: "csrf_token", Value: csrfToken})
		postRec := httptest.NewRecorder()
		csrf.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusOK {
			t.Errorf("POST with form token returned %d, want 200", postRec.Code)
		}
	})

	t.Run("POST with mismatched token returns 403", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/foo", nil)
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "real-token"})
		req.Header.Set("X-CSRF-Token", "wrong-token")
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("POST with bad token returned %d, want 403", rec.Code)
		}
	})

	t.Run("git endpoints bypass CSRF", func(t *testing.T) {
		for _, path := range []string{"/owner/repo/info/refs", "/owner/repo/git-upload-pack", "/owner/repo/git-receive-pack"} {
			req := httptest.NewRequest("POST", path, nil)
			rec := httptest.NewRecorder()
			csrf.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("git endpoint %s returned %d, want 200", path, rec.Code)
			}
		}
	})

	t.Run("OAuth token endpoint bypasses CSRF", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader("grant_type=authorization_code"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("/oauth/token returned %d, want 200", rec.Code)
		}
	})

	t.Run("device login endpoints bypass CSRF", func(t *testing.T) {
		for _, path := range []string{"/api/auth/device/code", "/api/auth/device/token"} {
			req := httptest.NewRequest("POST", path, strings.NewReader("scope=repo:read"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			csrf.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("%s returned %d, want 200", path, rec.Code)
			}
		}
	})

	t.Run("Bearer token bypasses CSRF", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/foo", nil)
		req.Header.Set("Authorization", "Bearer valid-token-here")
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("Bearer request returned %d, want 200", rec.Code)
		}
	})

	t.Run("garbage Authorization header does NOT bypass CSRF", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/foo", nil)
		req.Header.Set("Authorization", "garbage")
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("garbage auth header returned %d, want 403", rec.Code)
		}
	})

	t.Run("empty Bearer does NOT bypass CSRF", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/foo", nil)
		req.Header.Set("Authorization", "Bearer ")
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("empty Bearer returned %d, want 403", rec.Code)
		}
	})

	t.Run("Secure flag set when configured", func(t *testing.T) {
		secureCsrf := CSRF(true)(okHandler)
		req := httptest.NewRequest("GET", "/", nil)
		rec := httptest.NewRecorder()
		secureCsrf.ServeHTTP(rec, req)
		for _, c := range rec.Result().Cookies() {
			if c.Name == "csrf_token" && !c.Secure {
				t.Error("csrf_token cookie should have Secure flag when configured")
			}
		}
	})
}

func TestCSRFTokenInContext(t *testing.T) {
	var seen string
	csrf := CSRF(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = CSRFToken(r.Context())
	}))

	t.Run("a first visit sees the token its cookie sets", func(t *testing.T) {
		rec := httptest.NewRecorder()
		csrf.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		var cookie string
		for _, c := range rec.Result().Cookies() {
			if c.Name == "csrf_token" {
				cookie = c.Value
			}
		}
		if cookie == "" || seen != cookie {
			t.Errorf("context token %q, cookie %q; want equal and set", seen, cookie)
		}
	})

	t.Run("a returning visit sees its cookie's token", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "abc123"})
		csrf.ServeHTTP(httptest.NewRecorder(), req)
		if seen != "abc123" {
			t.Errorf("context token %q, want abc123", seen)
		}
	})

	t.Run("a validated POST still carries the token", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/issues", strings.NewReader("csrf_token=abc123"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "abc123"})
		rec := httptest.NewRecorder()
		seen = ""
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || seen != "abc123" {
			t.Errorf("got %d with token %q", rec.Code, seen)
		}
	})

	if got := CSRFToken(context.Background()); got != "" {
		t.Errorf("no middleware: got %q, want empty", got)
	}
}

func TestIsGitEndpoint(t *testing.T) {
	for path, want := range map[string]bool{
		"/alice/repo/info/refs":                  true,
		"/alice/repo.git/info/refs":              true,
		"/alice/repo/git-upload-pack":            true,
		"/alice/repo.git/git-receive-pack":       true,
		"/alice/repo/edit/main/info/refs":        false,
		"/alice/repo/edit/main/git-receive-pack": false,
		"/alice/git-receive-pack":                false,
		"//repo/git-receive-pack":                false,
		"/alice/repo/info/refs/x":                false,
	} {
		if got := isGitEndpoint(path); got != want {
			t.Errorf("isGitEndpoint(%q) = %v, want %v", path, got, want)
		}
	}
}
