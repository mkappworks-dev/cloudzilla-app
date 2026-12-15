package middleware

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	ResourceCore    = "core"
	ResourceGit     = "git"
	ResourceArchive = "archive"
	ResourceSearch  = "search"
	// ResourceRegistry is /v2/*. /v2/token is core: it is one cheap call per docker command, not per layer.
	ResourceRegistry = "registry"
	// ResourceLFS is the Git LFS endpoints: a clone makes one request per large file.
	ResourceLFS = "lfs"
)

// RateBudget is a resource's budget per window for signed-in and anonymous
// subjects. Zero is unlimited.
type RateBudget struct {
	Authenticated int
	Anonymous     int
}

// APIRateLimitConfig configures APIRateLimit.
type APIRateLimitConfig struct {
	LFS interface {
		RateSubject(token string) (string, bool)
	}
	Window  time.Duration
	Budgets map[string]RateBudget // by resource; a missing resource is unlimited

	JWTSecret  string
	CookieName string
	PAT        PATValidator
	OAuth      OAuthTokenResolver
	// Registry reads the user out of a registry token; nil counts every /v2 request against its IP.
	Registry RegistryVerifier

	// OnLimited writes the 429 and its body; the rate-limit headers are already set.
	OnLimited http.HandlerFunc
}

// exemptPaths, with everything under /static/ and /avatars/, are never
// counted: one page can load dozens of avatars, each cached for a year.
var exemptPaths = map[string]bool{
	"/htmx.min.js":   true,
	"/alpine.min.js": true,
	"/favicon.ico":   true,
}

// APIRateLimit charges each request to its subject's budget for one resource.
// It runs before routing, so it resolves credentials itself and leaves what it
// looked up in the request context for auth to reuse.
func APIRateLimit(cfg APIRateLimitConfig) func(http.Handler) http.Handler {
	return newAPIRateLimiter(cfg, time.Now).middleware
}

type apiRateLimiter struct {
	cfg     APIRateLimitConfig
	counter *fixedWindow
}

func newAPIRateLimiter(cfg APIRateLimitConfig, now func() time.Time) *apiRateLimiter {
	if cfg.OnLimited == nil {
		cfg.OnLimited = func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		}
	}
	return &apiRateLimiter{cfg: cfg, counter: newFixedWindow(cfg.Window, now)}
}

func (l *apiRateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resource, counted := classifyRequest(r)
		if !counted {
			next.ServeHTTP(w, r)
			return
		}
		r, subject, signedIn := l.subject(r, resource)
		budget := l.cfg.Budgets[resource]
		limit := budget.Anonymous
		if signedIn {
			limit = budget.Authenticated
		}
		if limit == 0 {
			next.ServeHTTP(w, r)
			return
		}
		remaining, reset, ok := l.counter.take(resource+":"+subject, limit)
		h := w.Header()
		h.Set("X-RateLimit-Limit", strconv.Itoa(limit))
		h.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		h.Set("X-RateLimit-Reset", strconv.FormatInt(reset.Add(time.Second-1).Unix(), 10))
		h.Set("X-RateLimit-Resource", resource)
		if !ok {
			setRetryAfter(w, reset.Sub(l.counter.now()))
			l.cfg.OnLimited(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// subject returns the bucket r counts against, and r carrying any token it
// looked up. A credential that doesn't verify counts against the IP, so random
// tokens can't buy fresh buckets. The bucket never grants access, which is why
// a session JWT's signature is enough here: auth still checks its version.
func (l *apiRateLimiter) subject(r *http.Request, resource string) (*http.Request, string, bool) {
	ipKey := "ip:" + rateLimitKey(r)
	if resource == ResourceRegistry {
		subject, signedIn := l.registrySubject(r, ipKey)
		return r, subject, signedIn
	}
	raw := extractToken(r, l.cfg.CookieName)
	if resource == ResourceLFS && l.cfg.LFS != nil {
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "LFS "); ok {
			if subject, ok := l.cfg.LFS.RateSubject(token); ok {
				return r, subject, true
			}
			return r, ipKey, false
		}
	}
	if raw == "" && (resource == ResourceGit || resource == ResourceLFS || r.URL.Path == "/v2/token" || genericAPIPath(r.URL.Path) || genericDownloadPath(r.URL.Path)) {
		// git sends a PAT as the Basic-auth password; see resolveGitUser. So do docker, to the token endpoint, and curl, to the generic paths.
		if _, password, ok := r.BasicAuth(); ok && strings.HasPrefix(password, "czp_") {
			raw = password
		}
	}
	if raw == "" {
		return r, ipKey, false
	}
	if strings.HasPrefix(raw, "czp_") {
		if l.cfg.PAT == nil {
			return r, ipKey, false
		}
		token, user, err := l.cfg.PAT.Validate(r.Context(), raw)
		r = withCredential(r, resolvedCredential{raw: raw, kind: credentialPAT, token: token, user: user, err: err})
		// A key-bound token proves nothing without its signature, which only auth can
		// check, so a leaked one mustn't spend its owner's budget.
		if err != nil || token.SigningKey != "" {
			return r, ipKey, false
		}
		return r, tokenBucket(user.ID), true
	}
	if claims, ok := parseSessionJWT(l.cfg.JWTSecret, raw); ok {
		return withCredential(r, resolvedCredential{raw: raw, kind: credentialSession}), "user:" + strconv.FormatInt(claims.UserID, 10) + ":web", true
	}
	if l.cfg.OAuth == nil {
		return r, ipKey, false
	}
	user, scopes, err := l.cfg.OAuth.ResolveOAuthToken(r.Context(), raw)
	r = withCredential(r, resolvedCredential{raw: raw, kind: credentialOAuth, user: user, scopes: scopes, err: err})
	if err != nil {
		return r, ipKey, false
	}
	return r, tokenBucket(user.ID), true
}

// registrySubject buckets a /v2 request by the user in its registry token. It never looks at OAuth tokens, whose
// lookup is a database read on every layer of a pull.
func (l *apiRateLimiter) registrySubject(r *http.Request, ipKey string) (string, bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || l.cfg.Registry == nil {
		return ipKey, false
	}
	claims, err := l.cfg.Registry.VerifyToken(raw)
	if err != nil || claims.UserID == 0 {
		return ipKey, false
	}
	return "user:" + strconv.FormatInt(claims.UserID, 10) + ":registry", true
}

// All of a user's tokens share one bucket, so minting more doesn't raise the budget.
func tokenBucket(userID int64) string {
	return "user:" + strconv.FormatInt(userID, 10) + ":token"
}

// classifyRequest names the resource r is charged to, or reports that r isn't counted.
func classifyRequest(r *http.Request) (string, bool) {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	// Runners poll and heartbeat on a fixed schedule from one address, and every call carries a 256-bit token.
	if exemptPaths[path] || strings.HasPrefix(path, "/static/") || strings.HasPrefix(path, "/avatars/") || strings.HasPrefix(path, "/api/runner/") {
		return "", false
	}
	if path == "/search" || path == "/search/code" || path == "/search/suggest" || path == "/search/palette" || path == "/search/palette/files" {
		return ResourceSearch, true
	}
	seg := pathSegments(r)
	if seg[0] == "api" {
		return ResourceCore, true
	}
	if seg[0] == "v2" {
		if len(seg) == 2 && seg[1] == "token" {
			return ResourceCore, true
		}
		return ResourceRegistry, true
	}
	if isLFSPath(path) {
		return ResourceLFS, true
	}
	switch {
	case len(seg) == 4 && seg[2] == "info" && seg[3] == "refs",
		len(seg) == 3 && (seg[2] == "git-upload-pack" || seg[2] == "git-receive-pack"):
		return ResourceGit, true
	case len(seg) >= 4 && seg[2] == "archive",
		len(seg) == 4 && seg[2] == "commit" && (strings.HasSuffix(seg[3], ".patch") || strings.HasSuffix(seg[3], ".diff")):
		return ResourceArchive, true
	}
	return ResourceCore, true
}
