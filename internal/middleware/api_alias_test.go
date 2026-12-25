package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func aliased(req *http.Request) *http.Request {
	var got *http.Request
	APIAlias(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r })).ServeHTTP(httptest.NewRecorder(), req)
	return got
}

// underBothPrefixes is the request as the later middleware sees it, sent to target and to its unversioned alias.
func underBothPrefixes(method, target string) []*http.Request {
	reqs := []*http.Request{aliased(httptest.NewRequest(method, target, nil))}
	if rest, ok := strings.CutPrefix(target, apiPrefix); ok {
		reqs = append(reqs, aliased(httptest.NewRequest(method, unversionedAPI+rest, nil)))
	}
	return reqs
}

func TestAPIAlias(t *testing.T) {
	for _, tc := range []struct{ sent, want string }{
		{"/api/user", "/api/v1/user"},
		{"/api/repos/", "/api/v1/repos/"},
		{"/api/repos/a/b/branches/feat%2Fx?page=2", "/api/v1/repos/a/b/branches/feat%2Fx?page=2"},
		{"/api/users/v1", "/api/v1/users/v1"},
		{"/api/v1/user", "/api/v1/user"},
		{"/api/v1", "/api/v1"},
		{"/api/v10/user", "/api/v1/v10/user"},
		{"/api/runner/claim?wait=30", "/api/runner/claim?wait=30"},
		{"/api/runners", "/api/v1/runners"},
		{"/api/%761/user", "/api/v1/%761/user"},
		{"/api%2Fuser", "/api%2Fuser"},
		{"/%61pi/user", "/%61pi/user"},
		{"/apis/user", "/apis/user"},
		{"/acme/api/issues", "/acme/api/issues"},
		{"/v2/acme/app/tags/list", "/v2/acme/app/tags/list"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.sent, nil)
		got := aliased(req)
		if got.URL.RequestURI() != tc.want {
			t.Errorf("%s is served as %s, want %s", tc.sent, got.URL.RequestURI(), tc.want)
		}
		if sentTarget(got) != tc.sent || req.URL.RequestURI() != tc.sent {
			t.Errorf("%s: sentTarget = %s, outer request = %s; want both as sent", tc.sent, sentTarget(got), req.URL.RequestURI())
		}
	}
}

func TestCSRF_ExemptionsHoldUnderBothPrefixes(t *testing.T) {
	csrf := CSRF(false)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, tc := range []struct {
		method, target string
		basic          bool
		want           int
	}{
		{"POST", "/api/v1/auth/device/code", false, http.StatusOK},
		{"POST", "/api/v1/auth/device/token", false, http.StatusOK},
		{"POST", "/api/v1/auth/login", false, http.StatusForbidden},
		{"PUT", "/api/v1/repos/o/r/packages/generic/tool/1.0/a.bin", true, http.StatusOK},
		{"PUT", "/api/v1/repos/o/r/packages/generic/tool/1.0/a.bin", false, http.StatusForbidden},
		{"POST", "/api/v1/repos/o/r/issues", true, http.StatusForbidden},
		{"POST", "/api/runner/claim", false, http.StatusOK},
		{"POST", "/api/v1/runner/claim", false, http.StatusForbidden},
	} {
		for _, req := range underBothPrefixes(tc.method, tc.target) {
			if tc.target == "/api/v1/runner/claim" && sentTarget(req) != tc.target {
				continue // the runner's own path, not an alias
			}
			if tc.basic {
				req.SetBasicAuth("u", "czp_x")
			}
			rec := httptest.NewRecorder()
			csrf.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("%s %s (basic %v) = %d, want %d", tc.method, sentTarget(req), tc.basic, rec.Code, tc.want)
			}
		}
	}
}
