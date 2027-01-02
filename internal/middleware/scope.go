package middleware

import (
	"net/http"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Scope lists are "any one of", narrowest first: the first entry is what an
// insufficient_scope challenge tells the client to request.
var (
	readScopes  = []string{model.ScopeRepoRead, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite}
	writeScopes = []string{model.ScopeRepoWrite}
	issueScopes = []string{model.ScopeIssuesWrite, model.ScopeRepoWrite}
	pullScopes  = []string{model.ScopePullsWrite, model.ScopeRepoWrite}
	adminScopes = []string{model.ScopeRepoAdmin}
	auditScopes = []string{model.ScopeAuditRead}

	// Registry scopes stand alone: no repo:* scope admits a package route, and a packages:* scope admits nothing else
	// except whoami, which cz auth login calls to verify any token it mints.
	// Write admits reads as repo:write does, because docker push asks for pull and push together.
	packageReadScopes  = []string{model.ScopePackagesRead, model.ScopePackagesWrite}
	packageWriteScopes = []string{model.ScopePackagesWrite}
	whoamiScopes       = append(append([]string{}, readScopes...), model.ScopePackagesRead, model.ScopePackagesWrite, model.ScopeAuditRead)
)

// Sub-resources of /api/v1/repos/{owner}/{repo} that administer it. Only a personal
// access token with repo:admin reaches them; OAuth apps can't be granted it.
var repoAdminResources = map[string]bool{
	"collaborators": true,
	"keys":          true,
	"hooks":         true,
	"transfer":      true,
	"delete":        true,
	"mirror":        true,
	// push-mirrors is left out on purpose: push mirrors are managed from a browser session only (docs/repo-mirrors.md).
}

// Sub-resources of /api/v1/repos/{owner}/{repo} that hold repository content.
// Everything else there administers the repo (hooks, collaborators, keys,
// topics, transfer, delete, …) and stays closed to scoped tokens.
var repoContentResources = map[string]bool{
	"issues":       true,
	"pulls":        true,
	"stacks":       true,
	"queue":        true,
	"labels":       true,
	"milestones":   true,
	"releases":     true,
	"statuses":     true,
	"commits":      true,
	"contents":     true,
	"compare":      true,
	"branches":     true,
	"invite-lists": true,
	"tags":         true,
	"comments":     true,
	"stargazers":   true,
	"star":         true,
	"watch":        true,
	"fork":         true,
	"projects":     true,
	"wiki":         true,
	"discussions":  true,
	"actions":      true,
}

// pathSegments splits the path chi routes on, so an encoded "%2F" cannot shift
// segments between what the router matches and what a policy here sees.
func pathSegments(r *http.Request) []string {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	return strings.Split(strings.Trim(path, "/"), "/")
}

// Reports whether r stays within targets: repositories ("owner/repo") and organizations ("org", which covers
// its own routes and every repository it owns). Creating in the caller's own account is never covered; any
// other request that names neither is left to the token's scopes. A repo route outside /api/v1/repos must be one
// gitTransportScopes lists, or targets don't limit it.
func TargetAllows(targets []string, r *http.Request) bool {
	seg := pathSegments(r)
	api, _ := apiSegments(seg)
	switch {
	case len(api) >= 3 && api[0] == "repos":
		return model.TargetsCover(targets, api[1], api[2])
	case len(api) >= 2 && api[0] == "orgs":
		return model.TargetsCoverOrg(targets, api[1])
	case r.Method == http.MethodPost && createsInOwnAccount(api):
		return false
	case seg[0] != "api" && gitTransportScopes(r, seg) != nil:
		return model.TargetsCover(targets, seg[0], strings.TrimSuffix(seg[1], ".git"))
	default:
		return true
	}
}

func createsInOwnAccount(api []string) bool {
	return len(api) >= 1 && api[0] == "repos" &&
		(len(api) == 1 || len(api) == 2 && api[1] == "from-template")
}

// Any one of the returned scopes admits r. Only routes matched here are open to scoped tokens; nil means closed.
func acceptedScopes(r *http.Request) []string {
	seg := pathSegments(r)
	read := r.Method == http.MethodGet || r.Method == http.MethodHead

	if api, ok := apiSegments(seg); ok {
		switch api[0] {
		case "repos":
			return repoAPIScopes(api[1:], read)
		case "orgs":
			switch {
			case read && (len(api) == 2 || len(api) == 3 && api[2] == "members"):
				return readScopes
			case !read && len(api) == 3 && api[2] == "repos":
				return writeScopes
			case read && len(api) >= 3 && api[2] == "teams":
				return readScopes
			case !read && len(api) >= 3 && api[2] == "teams":
				return adminScopes
			case len(api) >= 3 && api[2] == "hooks": // list included: it returns webhook URLs
				return adminScopes
			case !read && len(api) >= 3 && (api[2] == "members" || api[2] == "transfer" || api[2] == "delete"):
				return adminScopes
			}
		case "user": // only the exact /api/v1/user; everything under it administers the account
			if read && len(api) == 1 {
				return whoamiScopes
			}
		case "admin":
			if read && len(api) == 2 && api[1] == "audit-log" {
				return auditScopes
			}
		case "users":
			if read && (len(api) == 2 || len(api) == 3 && api[2] == "repos") {
				return readScopes
			}
		}
		return nil
	}
	if seg[0] == "api" {
		return nil
	}
	return gitTransportScopes(r, seg)
}

func repoAPIScopes(rest []string, read bool) []string {
	switch {
	case len(rest) == 0:
		if read {
			return readScopes
		}
		return writeScopes
	case len(rest) == 1:
		if !read && rest[0] == "from-template" {
			return writeScopes
		}
		return nil
	case len(rest) == 2: // the repo itself; PATCH changes its settings
		if read {
			return readScopes
		}
		return nil
	}

	sub := rest[2:]
	if sub[0] == "packages" {
		if read {
			return packageReadScopes
		}
		return packageWriteScopes
	}
	if repoAdminResources[sub[0]] {
		return adminScopes
	}
	if !repoContentResources[sub[0]] || sub[0] == "branches" && len(sub) >= 2 && sub[1] == "protections" {
		return nil
	}
	switch {
	case read:
		return readScopes
	case sub[0] == "issues":
		return issueScopes
	case sub[0] == "pulls" && len(sub) == 5 && sub[2] == "line_comments" && sub[4] == "apply":
		return writeScopes // applying a suggestion commits to the head branch
	case sub[0] == "pulls" && len(sub) == 3 && (sub[2] == "update-branch" || sub[2] == "resolve-conflicts" || sub[2] == "restack" || sub[2] == "reveal" || sub[2] == "revert" || sub[2] == "queue"),
		sub[0] == "pulls" && len(sub) == 4 && (sub[2] == "restack" && sub[3] == "resolve" || sub[2] == "suggestions" && sub[3] == "apply"):
		return writeScopes // writes a branch, or publishes
	case sub[0] == "pulls" || sub[0] == "stacks":
		return pullScopes
	}
	return writeScopes
}

func gitTransportScopes(r *http.Request, seg []string) []string {
	switch {
	case len(seg) == 7 && seg[2] == "packages" && seg[3] == "generic":
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return packageReadScopes
		}
		return nil
	case len(seg) == 6 && seg[2] == "releases" && seg[3] == "download":
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return readScopes
		}
		return nil
	// The batch POST also asks for uploads; its handler requires AllowsRepoWrite for those.
	case len(seg) == 6 && seg[2] == "info" && seg[3] == "lfs" && seg[4] == "objects" && seg[5] == "batch":
		return readScopes
	case len(seg) == 5 && seg[2] == "lfs" && seg[3] == "objects":
		if r.Method == http.MethodPut {
			return writeScopes
		}
		return readScopes
	case len(seg) == 4 && seg[2] == "info" && seg[3] == "refs":
		if r.URL.Query().Get("service") == "git-receive-pack" {
			return writeScopes
		}
		return readScopes
	case len(seg) == 3 && seg[2] == "git-upload-pack":
		return readScopes
	case len(seg) == 3 && seg[2] == "git-receive-pack":
		return writeScopes
	}
	return nil
}

func AllowsRepoWrite(c Claims) bool {
	return !c.Scoped || slices.ContainsFunc(writeScopes, c.HasScope)
}

// FromApp reports whether an OAuth app or a Workflow acts here for the person.
func (c Claims) FromApp() bool { return c.Scoped && !c.PAT }

// RefuseOAuthApps closes a route that a personal access token with the same scopes may use.
func RefuseOAuthApps(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, ok := ClaimsFromContext(r.Context()); ok && c.FromApp() {
			WriteInsufficientScope(w, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ScopeAllows(c Claims, r *http.Request) bool {
	return !c.Scoped || slices.ContainsFunc(acceptedScopes(r), c.HasScope)
}

func RequiredScope(r *http.Request) string {
	if accepted := acceptedScopes(r); len(accepted) > 0 {
		return accepted[0]
	}
	return ""
}

// RFC 6750 §3.1. scope is "" when no scope would admit the request.
func WriteInsufficientScope(w http.ResponseWriter, scope string) {
	challenge := `Bearer error="insufficient_scope"`
	if scope != "" {
		challenge += `, scope="` + scope + `"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"insufficient_scope"}`))
}
