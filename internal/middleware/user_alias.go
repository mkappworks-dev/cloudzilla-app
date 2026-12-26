package middleware

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type UserAliasResolver interface {
	ResolveAlias(ctx context.Context, name string) (*model.User, error)
}

const usersAPIPrefix = "/api/v1/users/"

// UserAlias redirects /api/v1/users/{former name} and below, on a 404 only, as RepoAlias does. Profiles are public, so
// there is no visibility to check.
func UserAlias(res UserAliasResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path, ok := strings.CutPrefix(r.URL.EscapedPath(), usersAPIPrefix)
			segment, rest, _ := strings.Cut(path, "/")
			name, err := url.PathUnescape(segment)
			if !ok || err != nil || name == "" {
				next.ServeHTTP(w, r)
				return
			}
			cw := &missHold{ResponseWriter: w}
			next.ServeHTTP(cw, r)
			if !cw.held {
				return
			}
			user, err := res.ResolveAlias(r.Context(), name)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					slog.Error("resolve user alias", "error", err, "name", name)
				}
				cw.release()
				return
			}
			to := usersAPIPrefix + url.PathEscape(user.Username)
			if rest != "" {
				to += "/" + rest
			}
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			w.Header().Del("Content-Type")
			w.Header().Del("Content-Length")
			w.Header().Set("Location", to)
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMovedPermanently)
				return
			}
			w.WriteHeader(http.StatusPermanentRedirect)
		})
	}
}
