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

	// Registry scopes stand alone: no repo:* scope admits a package route, and a packages:* scope admits nothing else
	// except whoami, which cz auth login calls to verify any token it mints.
	// Write admits reads as repo:write does, because docker push asks for pull and push together.
	packageReadScopes  = []string{model.ScopePackagesRead, model.ScopePackagesWrite}
	packageWriteScopes = []string{model.ScopePackagesWrite}
	whoamiScopes       = append(append([]string{}, readScopes...), model.ScopePackagesRead, model.ScopePackagesWrite)
)

// Sub-resources of /api/repos/{owner}/{repo} that administer it. Only a personal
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

// Sub-resources of /api/repos/{owner}/{repo} that hold repository content.
// Everything else there administers the repo (hooks, collaborators, keys,
// topics, transfer, delete, …) and stays closed to scoped tokens.
var repoContentResources = map[string]bool{
	"issues":      true,
	"pulls":       true,
	"labels":      true,
	"milestones":  true,
	"releases":    true,
	"statuses":    true,
	"commits":     true,
	"contents":    true,
	"compare":     true,
	"branches":    true,
	"tags":        true,
	"comments":    true,
	"stargazers":  true,
	"star":        true,
	"watch":       true,
	"fork":        true,
	"projects":    true,
	"wiki":        true,
	"discussions": true,
	"actions":     true,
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

// TargetAllows reports whether r stays within targets, the repositories
// ("owner/repo") and organizations ("org") a token is limited to. An
// organization covers its own routes and every repository it owns. Creating in
// the caller's own account is never covered; any other request that names
// neither is left to the token's scopes. A repo route outside
// /api/repos must be one gitTransportScopes lists, or targets don't limit it.
func TargetAllows(targets []string, r *http.Request) bool {
	seg := pathSegments(r)
	switch {
	case len(seg) >= 4 && seg[0] == "api" && seg[1] == "repos":
		return model.TargetsCover(targets, seg[2], seg[3])
	case len(seg) >= 3 && seg[0] == "api" && seg[1] == "orgs":
		return model.TargetsCoverOrg(targets, seg[2])
	case r.Method == http.MethodPost && createsInOwnAccount(seg):
		return false
	case seg[0] != "api" && gitTransportScopes(r, seg) != nil:
		return model.TargetsCover(targets, seg[0], strings.TrimSuffix(seg[1], ".git"))
	default:
		return true
	}
}

func createsInOwnAccount(seg []string) bool {
	return len(seg) >= 2 && seg[0] == "api" && seg[1] == "repos" &&
		(len(seg) == 2 || len(seg) == 3 && seg[2] == "from-template")
}

// acceptedScopes returns the scopes, any one of which admits a scoped token to r.
// Only routes matched here are open to scoped tokens; nil means closed.
func acceptedScopes(r *http.Request) []string {
	seg := pathSegments(r)
	read := r.Method == http.MethodGet || r.Method == http.MethodHead

	if seg[0] == "api" && len(seg) >= 2 {
		switch seg[1] {
		case "repos":
			return repoAPIScopes(seg[2:], read)
		case "orgs": // /api/orgs/{org}, /members, /repos
			switch {
			case read && (len(seg) == 3 || len(seg) == 4 && seg[3] == "members"):
				return readScopes
			case !read && len(seg) == 4 && seg[3] == "repos":
				return writeScopes
			case read && len(seg) >= 4 && seg[3] == "teams":
				return readScopes
			case !read && len(seg) >= 4 && seg[3] == "teams":
				return adminScopes
			case len(seg) >= 4 && seg[3] == "hooks": // list included: it returns webhook URLs
				return adminScopes
			case !read && len(seg) >= 4 && (seg[3] == "members" || seg[3] == "transfer" || seg[3] == "delete"):
				return adminScopes
			}
		case "user": // only the exact /api/user; everything under it administers the account
			if read && len(seg) == 2 {
				return whoamiScopes
			}
		case "users": // /api/users/{username}, /repos
			if read && (len(seg) == 3 || len(seg) == 4 && seg[3] == "repos") {
				return readScopes
			}
		}
		return nil
	}
	return gitTransportScopes(r, seg)
}

// repoAPIScopes handles /api/repos/{rest...}.
func repoAPIScopes(rest []string, read bool) []string {
	switch {
	case len(rest) == 0: // list or create repos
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
	case sub[0] == "pulls" && len(sub) == 3 && (sub[2] == "update-branch" || sub[2] == "resolve-conflicts"):
		return writeScopes // merges base into the head branch
	case sub[0] == "pulls":
		return pullScopes
	}
	return writeScopes
}

// gitTransportScopes handles /{owner}/{repo}/info/refs, git-upload-pack and git-receive-pack, and the generic
// package download /{owner}/{repo}/packages/generic/{name}/{version}/{filename}.
func gitTransportScopes(r *http.Request, seg []string) []string {
	switch {
	case len(seg) == 7 && seg[2] == "packages" && seg[3] == "generic":
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return packageReadScopes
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

// AllowsRepoWrite reports whether c's scopes admit writing repository content.
func AllowsRepoWrite(c Claims) bool {
	return !c.Scoped || slices.ContainsFunc(writeScopes, c.HasScope)
}

// ScopeAllows reports whether c may make r: always for unscoped claims, otherwise
// only when one of c's scopes admits r.
func ScopeAllows(c Claims, r *http.Request) bool {
	return !c.Scoped || slices.ContainsFunc(acceptedScopes(r), c.HasScope)
}

// RequiredScope returns the narrowest scope that admits r, or "" when no scope does.
func RequiredScope(r *http.Request) string {
	if accepted := acceptedScopes(r); len(accepted) > 0 {
		return accepted[0]
	}
	return ""
}

// WriteInsufficientScope refuses a scoped token (RFC 6750 §3.1). scope names the
// scope to request, or is "" when no scope would admit the request.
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
