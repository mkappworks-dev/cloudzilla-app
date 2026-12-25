package router_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeaders_OnPagesAPIAndRawFiles(t *testing.T) {
	h, archive := newArchiveRepo(t)
	repo := strings.TrimSuffix(archive, "/archive/")

	for _, target := range []string{repo, "/api/v1/user", repo + "/raw/main/README.md"} {
		rr := serve(h, httptest.NewRequest(http.MethodGet, target, nil))
		if got := rr.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s (%d): X-Frame-Options = %q, want DENY", target, rr.Code, got)
		}
		if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s (%d): X-Content-Type-Options = %q, want nosniff", target, rr.Code, got)
		}
		if got := rr.Header().Get("Referrer-Policy"); got == "" {
			t.Errorf("%s (%d): no Referrer-Policy", target, rr.Code)
		}
		if got := rr.Header().Get("Strict-Transport-Security"); got != "" {
			t.Errorf("%s: Strict-Transport-Security = %q on an http base_url", target, got)
		}
	}
}
