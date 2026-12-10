package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
)

// AllowlistGate is service.IPAllowlistGate.
type AllowlistGate interface {
	Allows(ctx context.Context, addr netip.Addr) (bool, error)
}

const (
	ipAllowlistRefusal     = "Your network address is not allowed to reach this server.\n"
	ipAllowlistUnavailable = "This server can't check its IP allowlist right now. Try again shortly.\n"
)

// IPAllowlist refuses requests from addresses outside the Instance's IP
// allowlist. It runs after ClientIP. A signed-in superadmin is not exempt
// (ADR 0010), and refusals are logged, not audited: they come before sign-in
// and anyone can cause them.
func IPAllowlist(gate AllowlistGate) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// An unparsable address is the zero Addr, which no rule contains.
			addr, _ := netip.ParseAddr(RemoteIP(r))
			ok, err := gate.Allows(r.Context(), addr)
			if err != nil {
				writePlain(w, http.StatusServiceUnavailable, ipAllowlistUnavailable)
				return
			}
			if !ok {
				slog.Warn("ip allowlist refused a request", "remote", RemoteIP(r), "method", r.Method, "path", r.URL.Path)
				writePlain(w, http.StatusForbidden, ipAllowlistRefusal)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writePlain(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}
