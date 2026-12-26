package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const scimAPIPrefix = "/api/scim/"

type SCIMVerifier interface {
	VerifyToken(ctx context.Context, raw string) (*model.SCIMToken, error)
	Enabled(ctx context.Context) (bool, error)
}

// SCIMAuth admits the instance's SCIM token and nothing else: no session, personal token, OAuth token or Workflow token.
func SCIMAuth(v SCIMVerifier, unauthorized error, refuse func(w http.ResponseWriter, status int, detail string)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t, err := verifySCIMToken(r, v)
			if errors.Is(err, unauthorized) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="scim"`)
				refuse(w, http.StatusUnauthorized, "This needs a valid SCIM token.")
				return
			}
			if err != nil {
				slog.Error("scim token lookup", "error", err)
				refuse(w, http.StatusInternalServerError, "Internal error.")
				return
			}
			on, err := v.Enabled(r.Context())
			if err != nil {
				slog.Error("scim settings lookup", "error", err)
				refuse(w, http.StatusInternalServerError, "Internal error.")
				return
			}
			if !on {
				refuse(w, http.StatusForbidden, "SCIM is turned off on this instance.")
				return
			}
			next.ServeHTTP(w, r.WithContext(model.WithSCIMToken(r.Context(), t)))
		})
	}
}

func scimBearer(r *http.Request) string {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(raw)
}

func verifySCIMToken(r *http.Request, v SCIMVerifier) (*model.SCIMToken, error) {
	raw := scimBearer(r)
	if c, ok := credentialFor(r.Context(), raw); ok && c.kind == credentialSCIM {
		return c.scim, c.err
	}
	return v.VerifyToken(r.Context(), raw)
}
