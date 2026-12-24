package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// A nil grant with no error is a token that names no running Job.
type WorkflowTokenVerifier interface {
	VerifyWorkflowToken(ctx context.Context, raw string) (*jobgrant.Grant, error)
}

func WithWorkflowTokens(v WorkflowTokenVerifier) AuthOption {
	return func(o *authOptions) { o.workflowTokens = v }
}

// WorkflowToken is the request's Workflow token: a Bearer token, or the Basic password git, git-lfs and curl send.
func WorkflowToken(r *http.Request) string {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		_, raw, _ = r.BasicAuth()
	}
	if !strings.HasPrefix(raw, jobgrant.TokenPrefix) {
		return ""
	}
	return raw
}

func verifyWorkflowToken(r *http.Request, v WorkflowTokenVerifier, raw string) (*jobgrant.Grant, error) {
	if c, ok := credentialFor(r.Context(), raw); ok && c.kind == credentialWorkflow {
		return c.grant, c.err
	}
	if v == nil {
		return nil, nil
	}
	return v.VerifyWorkflowToken(r.Context(), raw)
}

// serveWorkflowToken answers every request that carries a Workflow token, so a bad one is refused and never anonymous.
func (o authOptions) serveWorkflowToken(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
	raw := WorkflowToken(r)
	if raw == "" {
		return false
	}
	g, err := verifyWorkflowToken(r, o.workflowTokens, raw)
	if err != nil {
		slog.Error("verify workflow token", "error", err)
		writeTokenRefusal(w, http.StatusInternalServerError, "internal server error")
		return true
	}
	if g == nil {
		challenge := `Bearer error="invalid_token"`
		if _, _, basic := r.BasicAuth(); basic {
			challenge = `Basic realm="git"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
		writeTokenRefusal(w, http.StatusUnauthorized, "this workflow token is invalid or its job has finished")
		return true
	}

	route, open := workflowTokenRoute(r)
	if !open {
		writeTokenRefusal(w, http.StatusForbidden, "a workflow token can't use this route")
		return true
	}
	access := jobgrant.AccessNone
	if route.inRepo(g) {
		if missing := route.missing(g.Permissions); missing != "" {
			writeTokenRefusal(w, http.StatusForbidden, "this workflow token needs the permission "+missing)
			return true
		}
		access = jobgrant.AccessRead
		if route.write || route.mayWrite && g.Permissions.CanWrite(jobgrant.Contents) {
			access = jobgrant.AccessWrite
		}
	} else if route.write {
		writeTokenRefusal(w, http.StatusForbidden, "a workflow token only writes to its own repository")
		return true
	}

	claims := Claims{UserID: g.BotID, Username: g.BotName, Scoped: true}
	if g.Permissions.CanWrite(jobgrant.Contents) {
		// What handlers ask for before moving a branch through a route that also does less, such as PATCH on a pull request.
		claims.Scopes = []string{model.ScopeRepoWrite}
	}
	ctx := jobgrant.With(r.Context(), *g, access)
	next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, claimsKey, claims)))
	return true
}

func writeTokenRefusal(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

type tokenRoute struct {
	owner, repo string
	names       []string
	write       bool
	// mayWrite marks the LFS batch, whose body and not its path says whether it uploads.
	mayWrite bool
}

func (t tokenRoute) inRepo(g *jobgrant.Grant) bool {
	return strings.EqualFold(t.owner, g.OwnerName) && strings.EqualFold(t.repo, g.RepoName)
}

func (t tokenRoute) missing(p jobgrant.Permissions) string {
	for _, name := range t.names {
		if t.write && !p.CanWrite(name) {
			return name + ": write"
		}
		if !p.CanRead(name) {
			return name + ": read"
		}
	}
	return ""
}

// Sub-resources of /api/repos/{owner}/{repo} a Workflow token reaches, and the permission each needs. A resource that
// isn't here is closed; closedToWorkflowToken takes out routes under the ones that are.
var workflowTokenResources = map[string]string{
	"contents":   jobgrant.Contents,
	"compare":    jobgrant.Contents,
	"commits":    jobgrant.Contents,
	"branches":   jobgrant.Contents,
	"tags":       jobgrant.Contents,
	"releases":   jobgrant.Contents,
	"issues":     jobgrant.Issues,
	"labels":     jobgrant.Issues,
	"milestones": jobgrant.Issues,
	"pulls":      jobgrant.PullRequests,
	"stacks":     jobgrant.PullRequests,
	"statuses":   jobgrant.Statuses,
	"actions":    jobgrant.Actions,
	"packages":   jobgrant.Packages,
}

// State a person keeps for themselves, which every Job would share through the one bot.
var personalSubresources = []string{"subscription", "visit", "seen", "viewed_files"}

func closedToWorkflowToken(sub []string) bool {
	switch sub[0] {
	case "branches":
		return len(sub) >= 2 && sub[1] == "protections"
	case "packages":
		return len(sub) >= 2 && sub[1] != "generic"
	case "issues", "pulls":
		return len(sub) >= 3 && (slices.Contains(personalSubresources, sub[2]) || slices.Contains(personalSubresources, sub[len(sub)-1]))
	}
	return false
}

func movesPullBranch(sub []string) bool {
	if sub[0] != "pulls" || len(sub) < 3 {
		return false
	}
	switch sub[2] {
	case "update-branch", "restack", "resolve-conflicts", "head-branch", "suggestions":
		return true
	case "line_comments":
		return sub[len(sub)-1] == "apply"
	}
	return false
}

// workflowTokenRoute is the whole table of routes a Workflow token may call; false is closed, which is what a route
// nobody listed is.
func workflowTokenRoute(r *http.Request) (tokenRoute, bool) {
	seg := pathSegments(r)
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if seg[0] != "api" {
		return workflowTransportRoute(r, seg, read)
	}
	if len(seg) < 4 || seg[1] != "repos" {
		return tokenRoute{}, false
	}
	t := tokenRoute{owner: seg[2], repo: seg[3], write: !read}
	sub := seg[4:]
	if len(sub) == 0 {
		return t, read
	}
	name, ok := workflowTokenResources[sub[0]]
	if !ok || closedToWorkflowToken(sub) {
		return tokenRoute{}, false
	}
	t.names = []string{name}
	switch {
	case sub[0] == "commits" && len(sub) == 3 && sub[2] == "status":
		t.names = []string{jobgrant.Statuses}
	case !read && movesPullBranch(sub):
		t.names = []string{jobgrant.PullRequests, jobgrant.Contents}
	}
	return t, true
}

func workflowTransportRoute(r *http.Request, seg []string, read bool) (tokenRoute, bool) {
	scopes := gitTransportScopes(r, seg)
	if scopes == nil {
		return tokenRoute{}, false
	}
	t := tokenRoute{owner: seg[0], repo: strings.TrimSuffix(seg[1], ".git"), names: []string{jobgrant.Contents}}
	switch {
	case seg[2] == "packages":
		t.names = []string{jobgrant.Packages}
	case seg[2] == "info" && seg[3] == "lfs":
		t.mayWrite = true
	case seg[2] == "lfs":
		t.write = !read
	default:
		t.write = slices.Equal(scopes, writeScopes)
	}
	return t, true
}
