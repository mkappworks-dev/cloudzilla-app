package middleware

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const (
	apiPrefix       = "/api/v1/"
	unversionedAPI  = "/api/"
	runnerAPIPrefix = "/api/runner/"
)

type requestTargetKey struct{}

// APIAlias serves an unversioned /api path as its /api/v1 form. It must run ahead of everything that decides from the
// path, so that no rule has to know both forms. The runner and SCIM protocols keep
// their paths: installed runners and identity providers call them.
func APIAlias(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// chi routes on RawPath when it is set, so an encoded prefix is no alias either.
		routed := r.URL.RawPath
		if routed == "" {
			routed = r.URL.Path
		}
		if !isAPIAlias(routed) {
			next.ServeHTTP(w, r)
			return
		}
		u := *r.URL
		u.Path = versionedAPIPath(u.Path)
		if u.RawPath != "" {
			u.RawPath = versionedAPIPath(u.RawPath)
		}
		r2 := r.WithContext(context.WithValue(r.Context(), requestTargetKey{}, r.URL))
		r2.URL = &u
		next.ServeHTTP(w, r2)
	})
}

func isAPIAlias(path string) bool {
	return strings.HasPrefix(path, unversionedAPI) && !strings.HasPrefix(path+"/", apiPrefix) &&
		!strings.HasPrefix(path, runnerAPIPrefix) && !strings.HasPrefix(path, scimAPIPrefix)
}

func versionedAPIPath(path string) string {
	return apiPrefix + strings.TrimPrefix(path, unversionedAPI)
}

// sentTarget is the path and query as the client sent them, which is what a signed request's signature covers.
func sentTarget(r *http.Request) string {
	if u, ok := r.Context().Value(requestTargetKey{}).(*url.URL); ok {
		return u.RequestURI()
	}
	return r.URL.RequestURI()
}

// apiSegments is what follows /api/v1 in a split path. ok is false for any other path, the runner's and SCIM's included.
func apiSegments(seg []string) (rest []string, ok bool) {
	if len(seg) < 3 || seg[0] != "api" || seg[1] != "v1" {
		return nil, false
	}
	return seg[2:], true
}
