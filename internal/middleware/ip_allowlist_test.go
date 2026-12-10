package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
)

type fakeGate struct {
	allowed netip.Prefix
	err     error
}

func (g *fakeGate) Allows(_ context.Context, addr netip.Addr) (bool, error) {
	return g.allowed.Contains(addr), g.err
}

func TestIPAllowlist(t *testing.T) {
	trusted, _ := middleware.ParseTrustedProxies([]string{"10.0.0.0/8"})
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	for _, tc := range []struct {
		name, remote, xff string
		err               error
		want              int
	}{
		{name: "allowed", remote: "203.0.113.9:5000", want: http.StatusTeapot},
		{name: "refused", remote: "198.51.100.7:5000", want: http.StatusForbidden},
		{name: "mapped", remote: "[::ffff:203.0.113.9]:5000", want: http.StatusTeapot},
		{name: "via trusted proxy", remote: "10.1.2.3:5000", xff: "203.0.113.9", want: http.StatusTeapot},
		{name: "trusted proxy, outside client", remote: "10.1.2.3:5000", xff: "198.51.100.7", want: http.StatusForbidden},
		{name: "spoofed header", remote: "198.51.100.7:5000", xff: "203.0.113.9", want: http.StatusForbidden},
		{name: "rules not loaded", remote: "203.0.113.9:5000", err: errors.New("down"), want: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &fakeGate{allowed: netip.MustParsePrefix("203.0.113.0/24"), err: tc.err}
			h := middleware.ClientIP(trusted)(middleware.IPAllowlist(gate)(ok))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != tc.want {
				t.Fatalf("status = %d, want %d", rr.Code, tc.want)
			}
			if tc.want != http.StatusTeapot {
				body := rr.Body.String()
				if strings.Count(body, "\n") != 1 || !strings.HasSuffix(body, "\n") || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/plain") {
					t.Errorf("body %q (%s), want one line of text", body, rr.Header().Get("Content-Type"))
				}
			}
		})
	}
}
