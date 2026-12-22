package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const testSecret = "test-jwt-secret-32-bytes-minimum!"

var testUnauthorized http.HandlerFunc = func(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

var testForbidden http.HandlerFunc = func(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "forbidden", http.StatusForbidden)
}

func makeValidJWT(t *testing.T, userID int64, username string, superadmin bool) string {
	t.Helper()
	claims := jwt.MapClaims{
		"sub":           float64(userID),
		"username":      username,
		"is_superadmin": superadmin,
		"exp":           float64(time.Now().Add(time.Hour).Unix()),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("makeValidJWT: %v", err)
	}
	return signed
}

func makeExpiredJWT(t *testing.T) string {
	t.Helper()
	claims := jwt.MapClaims{
		"sub":      float64(1),
		"username": "alice",
		"exp":      float64(time.Now().Add(-time.Hour).Unix()),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, _ := tok.SignedString([]byte(testSecret))
	return signed
}

type stubPAT struct {
	token *model.AccessToken
	user  *model.User
	err   error
}

func (s *stubPAT) Validate(_ context.Context, _ string) (*model.AccessToken, *model.User, error) {
	return s.token, s.user, s.err
}
func (s *stubPAT) UpdateLastUsed(_ context.Context, _ int64) error { return nil }

type stubOAuth struct {
	user   *model.User
	scopes []string
	err    error
}

func (s *stubOAuth) ResolveOAuthToken(_ context.Context, _ string) (*model.User, []string, error) {
	return s.user, s.scopes, s.err
}

func okHandler(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func runAuth(mw func(http.Handler) http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)
	return rr
}

func TestAuth_ValidJWTInHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+makeValidJWT(t, 7, "alice", false))
	if rr := runAuth(Auth(testSecret, "cz_token", nil, nil, testUnauthorized), req); rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
}

func TestAuth_ValidJWTInCookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "cz_token", Value: makeValidJWT(t, 7, "alice", false)})
	if rr := runAuth(Auth(testSecret, "cz_token", nil, nil, testUnauthorized), req); rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
}

func TestAuth_ExpiredJWT_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+makeExpiredJWT(t))
	if rr := runAuth(Auth(testSecret, "cz_token", nil, nil, testUnauthorized), req); rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

// The middleware only trusts HMAC-SHA256.
func TestAuth_WrongAlgorithm_Unauthorized(t *testing.T) {
	claims := jwt.MapClaims{
		"sub": float64(1), "username": "alice",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	signed, _ := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	if rr := runAuth(Auth(testSecret, "cz_token", nil, nil, testUnauthorized), req); rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestAuth_NoToken_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if rr := runAuth(Auth(testSecret, "cz_token", nil, nil, testUnauthorized), req); rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestAuth_ValidPAT_InjectsScopedClaims(t *testing.T) {
	pat := &stubPAT{
		token: &model.AccessToken{ID: 1, Scopes: []string{model.ScopeRepoRead}},
		user:  &model.User{ID: 42, Username: "bob", IsSuperadmin: true},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/repos/bob/proj", nil)
	req.Header.Set("Authorization", "Bearer czp_validtoken")

	var got Claims
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = ClaimsFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rr := httptest.NewRecorder()
	Auth(testSecret, "cz_token", pat, nil, testUnauthorized)(handler).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}
	if got.UserID != 42 || got.Username != "bob" || !got.HasScope(model.ScopeRepoRead) || got.HasScope(model.ScopeRepoWrite) {
		t.Errorf("claims mismatch: %+v", got)
	}
	if got.IsSuperadmin {
		t.Error("a PAT must not carry superadmin")
	}
}

// Handlers name new repos' owner after claims.Username; an empty one puts them
// at the top of the repos root.
func TestAuth_OAuthToken_CarriesUsername(t *testing.T) {
	oauth := &stubOAuth{user: &model.User{ID: 42, Username: "bob", IsSuperadmin: true}, scopes: []string{model.ScopeRepoRead}}
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"Auth":         Auth(testSecret, "cz_token", nil, oauth, testUnauthorized),
		"OptionalAuth": OptionalAuth(testSecret, "cz_token", nil, oauth),
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/repos/bob/project", nil)
		req.Header.Set("Authorization", "Bearer 0123abcd")
		var got Claims
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = ClaimsFromContext(r.Context())
		})).ServeHTTP(httptest.NewRecorder(), req)
		if got.UserID != 42 || got.Username != "bob" || got.IsSuperadmin {
			t.Errorf("%s: want claims for bob without superadmin, got %+v", name, got)
		}
	}
}

// A token bound to a key needs a signed request; a validator that can't check
// signatures must refuse it rather than let it through.
func TestAuth_KeyBoundPATWithoutVerifier_Unauthorized(t *testing.T) {
	pat := &stubPAT{
		token: &model.AccessToken{ID: 1, SigningKey: "ssh-ed25519 AAAA"},
		user:  &model.User{ID: 42, Username: "bob"},
	}
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"Auth":         Auth(testSecret, "cz_token", pat, nil, testUnauthorized),
		"OptionalAuth": OptionalAuth(testSecret, "cz_token", pat, nil),
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/repos/bob/project", nil)
		req.Header.Set("Authorization", "Bearer czp_bound")
		reached := false
		rr := httptest.NewRecorder()
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })).ServeHTTP(rr, req)
		if reached || rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: reached handler %v, status %d; want 401", name, reached, rr.Code)
		}
	}
}

func TestAuth_InvalidPAT_Unauthorized(t *testing.T) {
	pat := &stubPAT{err: errors.New("invalid")}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer czp_bad")
	// PAT fails, falls through to JWT parse which also fails → 401
	if rr := runAuth(Auth(testSecret, "cz_token", pat, nil, testUnauthorized), req); rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestAuth_ClaimsInContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+makeValidJWT(t, 99, "charlie", true))

	var got Claims
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = ClaimsFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rr := httptest.NewRecorder()
	Auth(testSecret, "cz_token", nil, nil, testUnauthorized)(handler).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
	if got.UserID != 99 || got.Username != "charlie" || !got.IsSuperadmin {
		t.Errorf("claims mismatch: %+v", got)
	}
}

func TestOptionalAuth_NoToken_Passes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	var hasClaims bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasClaims = ClaimsFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rr := httptest.NewRecorder()
	OptionalAuth(testSecret, "cz_token", nil, nil)(handler).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
	if hasClaims {
		t.Error("expected no claims for unauthenticated request")
	}
}

func TestOptionalAuth_ValidToken_InjectsContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+makeValidJWT(t, 5, "dana", false))
	var got Claims
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = ClaimsFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rr := httptest.NewRecorder()
	OptionalAuth(testSecret, "cz_token", nil, nil)(handler).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
	if got.UserID != 5 || got.Username != "dana" {
		t.Errorf("claims mismatch: %+v", got)
	}
}

func TestOptionalAuth_ExpiredToken_Passes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+makeExpiredJWT(t))
	var hasClaims bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasClaims = ClaimsFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rr := httptest.NewRecorder()
	OptionalAuth(testSecret, "cz_token", nil, nil)(handler).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
	if hasClaims {
		t.Error("expired token should not inject claims in OptionalAuth")
	}
}

func TestRequireSuperadmin_Superadmin_Passes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	ctx := context.WithValue(req.Context(), claimsKey, Claims{UserID: 1, IsSuperadmin: true})
	rr := httptest.NewRecorder()
	RequireSuperadmin(testForbidden)(http.HandlerFunc(okHandler)).ServeHTTP(rr, req.WithContext(ctx))
	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
}

func TestRequireSuperadmin_RegularUser_Forbidden(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	ctx := context.WithValue(req.Context(), claimsKey, Claims{UserID: 2, IsSuperadmin: false})
	rr := httptest.NewRecorder()
	RequireSuperadmin(testForbidden)(http.HandlerFunc(okHandler)).ServeHTTP(rr, req.WithContext(ctx))
	if rr.Code != http.StatusForbidden {
		t.Errorf("want 403, got %d", rr.Code)
	}
}

func TestRequireSuperadmin_NoClaims_Forbidden(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rr := httptest.NewRecorder()
	RequireSuperadmin(testForbidden)(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("want 403, got %d", rr.Code)
	}
}

func TestExtractToken_HeaderWins(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer headertoken")
	req.AddCookie(&http.Cookie{Name: "cz_token", Value: "cookietoken"})
	if got := extractToken(req, "cz_token"); got != "headertoken" {
		t.Errorf("want header to win, got %q", got)
	}
}

func TestExtractToken_Cookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "cz_token", Value: "cookietoken"})
	if got := extractToken(req, "cz_token"); got != "cookietoken" {
		t.Errorf("want %q, got %q", "cookietoken", got)
	}
}

func TestExtractToken_None(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := extractToken(req, "cz_token"); got != "" {
		t.Errorf("want empty, got %q", got)
	}
}
