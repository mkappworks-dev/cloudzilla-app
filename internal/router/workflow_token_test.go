package router_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var allWorkflowPermissions = map[string]string{
	"contents": "write", "issues": "write", "pull-requests": "write", "statuses": "write", "actions": "write", "packages": "write",
}

func (e metaEnv) workflowToken(t *testing.T, perms map[string]string) string {
	t.Helper()
	tok, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.repoID, Permissions: perms})
	return tok
}

func (e metaEnv) bearer(method, target, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

// The /api routes a Workflow token reaches, each with the permissions it needs. A new route is closed until it is added
// to internal/middleware/workflow_token.go and here.
var workflowTokenAPIRoutes = map[string]string{
	"GET /api/repos/{owner}/{repo}": "",

	"GET /branches":              "contents: read",
	"GET /branches/*":            "contents: read",
	"POST /branches":             "contents: write",
	"DELETE /branches":           "contents: write",
	"GET /tags":                  "contents: read",
	"POST /tags":                 "contents: write",
	"DELETE /tags":               "contents: write",
	"GET /commits":               "contents: read",
	"GET /commits/{sha}":         "contents: read",
	"GET /contents":              "contents: read",
	"GET /contents/*":            "contents: read",
	"GET /compare/*":             "contents: read",
	"GET /commits/{sha}/status":  "statuses: read",
	"GET /statuses/{sha}":        "statuses: read",
	"POST /statuses/{sha}":       "statuses: write",
	"GET /releases":              "contents: read",
	"POST /releases":             "contents: write",
	"GET /releases/latest":       "contents: read",
	"GET /releases/{id}":         "contents: read",
	"PATCH /releases/{id}":       "contents: write",
	"DELETE /releases/{id}":      "contents: write",
	"GET /releases/{id}/title":   "contents: read",
	"PATCH /releases/{id}/title": "contents: write",
	"GET /releases/{id}/body":    "contents: read",
	"PATCH /releases/{id}/body":  "contents: write",

	"PATCH /releases/{id}/prerelease":        "contents: write",
	"PATCH /releases/{id}/publish":           "contents: write",
	"POST /releases/{id}/assets":             "contents: write",
	"DELETE /releases/{id}/assets/{assetID}": "contents: write",

	"GET /issues":                                       "issues: read",
	"POST /issues":                                      "issues: write",
	"GET /issues/{number}":                              "issues: read",
	"PATCH /issues/{number}":                            "issues: write",
	"POST /issues/{number}/state":                       "issues: write",
	"PATCH /issues/{number}/pin":                        "issues: write",
	"PATCH /issues/{number}/lock":                       "issues: write",
	"POST /issues/{number}/priority":                    "issues: write",
	"GET /issues/{number}/title":                        "issues: read",
	"PATCH /issues/{number}/title":                      "issues: write",
	"GET /issues/{number}/body":                         "issues: read",
	"PATCH /issues/{number}/body":                       "issues: write",
	"PATCH /issues/{number}/edit":                       "issues: write",
	"POST /issues/{number}/linked-pulls/{pullNumber}":   "issues: write",
	"DELETE /issues/{number}/linked-pulls/{pullNumber}": "issues: write",
	"GET /issues/{number}/comments":                     "issues: read",
	"POST /issues/{number}/comments":                    "issues: write",
	"PATCH /issues/{number}/comments/{commentID}":       "issues: write",
	"DELETE /issues/{number}/comments/{commentID}":      "issues: write",
	"POST /issues/{number}/labels/{labelID}":            "issues: write",
	"DELETE /issues/{number}/labels/{labelID}":          "issues: write",
	"POST /issues/{number}/assignees":                   "issues: write",
	"DELETE /issues/{number}/assignees":                 "issues: write",
	"POST /issues/{number}/milestone":                   "issues: write",
	"GET /labels":                                       "issues: read",
	"POST /labels":                                      "issues: write",
	"DELETE /labels/{id}":                               "issues: write",
	"GET /milestones":                                   "issues: read",
	"POST /milestones":                                  "issues: write",
	"GET /milestones/{number}":                          "issues: read",
	"PATCH /milestones/{number}":                        "issues: write",
	"DELETE /milestones/{number}":                       "issues: write",
	"GET /milestones/{number}/title":                    "issues: read",
	"PATCH /milestones/{number}/title":                  "issues: write",
	"GET /milestones/{number}/body":                     "issues: read",
	"PATCH /milestones/{number}/body":                   "issues: write",
	"GET /milestones/{number}/due":                      "issues: read",
	"PATCH /milestones/{number}/due":                    "issues: write",

	"GET /pulls":                                           "pull-requests: read",
	"POST /pulls":                                          "pull-requests: write",
	"GET /pulls/{number}":                                  "pull-requests: read",
	"PATCH /pulls/{number}":                                "pull-requests: write",
	"GET /pulls/{number}/stack":                            "pull-requests: read",
	"GET /pulls/{number}/reviews":                          "pull-requests: read",
	"POST /pulls/{number}/reviews":                         "pull-requests: write",
	"DELETE /pulls/{number}/reviews/pending":               "pull-requests: write",
	"POST /pulls/{number}/reviews/{reviewID}/dismiss":      "pull-requests: write",
	"POST /pulls/{number}/reviewers":                       "pull-requests: write",
	"DELETE /pulls/{number}/reviewers":                     "pull-requests: write",
	"POST /pulls/{number}/comments":                        "pull-requests: write",
	"PATCH /pulls/{number}/comments/{commentID}":           "pull-requests: write",
	"DELETE /pulls/{number}/comments/{commentID}":          "pull-requests: write",
	"POST /pulls/{number}/comments/{commentID}/resolve":    "pull-requests: write",
	"POST /pulls/{number}/comments/{commentID}/unresolve":  "pull-requests: write",
	"GET /pulls/{number}/line_comments":                    "pull-requests: read",
	"POST /pulls/{number}/line_comments":                   "pull-requests: write",
	"GET /pulls/{number}/line_comments/form":               "pull-requests: read",
	"PATCH /pulls/{number}/line_comments/{id}":             "pull-requests: write",
	"DELETE /pulls/{number}/line_comments/{id}":            "pull-requests: write",
	"POST /pulls/{number}/review_threads/{id}/resolve":     "pull-requests: write",
	"POST /pulls/{number}/review_threads/{id}/unresolve":   "pull-requests: write",
	"POST /pulls/{number}/labels/{labelID}":                "pull-requests: write",
	"DELETE /pulls/{number}/labels/{labelID}":              "pull-requests: write",
	"POST /pulls/{number}/linked-issues/{issueNumber}":     "pull-requests: write",
	"DELETE /pulls/{number}/linked-issues/{issueNumber}":   "pull-requests: write",
	"POST /pulls/{number}/assignees":                       "pull-requests: write",
	"DELETE /pulls/{number}/assignees":                     "pull-requests: write",
	"POST /pulls/{number}/milestone":                       "pull-requests: write",
	"POST /stacks":                                         "pull-requests: write",
	"POST /pulls/{number}/update-branch":                   "pull-requests: write, contents: write",
	"POST /pulls/{number}/restack":                         "pull-requests: write, contents: write",
	"POST /pulls/{number}/restack/resolve":                 "pull-requests: write, contents: write",
	"POST /pulls/{number}/resolve-conflicts":               "pull-requests: write, contents: write",
	"DELETE /pulls/{number}/head-branch":                   "pull-requests: write, contents: write",
	"POST /pulls/{number}/head-branch":                     "pull-requests: write, contents: write",
	"POST /pulls/{number}/line_comments/{id}/apply":        "pull-requests: write, contents: write",
	"POST /pulls/{number}/suggestions/apply":               "pull-requests: write, contents: write",
	"GET /actions/runs":                                    "actions: read",
	"GET /actions/runs/{number}":                           "actions: read",
	"POST /actions/runs/{number}/cancel":                   "actions: write",
	"POST /actions/runs/{number}/rerun":                    "actions: write",
	"POST /actions/dispatch":                               "actions: write",
	"GET /actions/runs/{number}/jobs/{jobID}/logs":         "actions: read",
	"GET /actions/runs/{number}/jobs/{jobID}/logs/search":  "actions: read",
	"GET /actions/runs/{number}/artifacts":                 "actions: read",
	"GET /packages":                                        "packages: read",
	"GET /packages/generic/{name}":                         "packages: read",
	"DELETE /packages/generic/{name}":                      "packages: write",
	"DELETE /packages/generic/{name}/{version}":            "packages: write",
	"PUT /packages/generic/{name}/{version}/{filename}":    "packages: write",
	"DELETE /packages/generic/{name}/{version}/{filename}": "packages: write",
}

var (
	workflowRouteParam = regexp.MustCompile(`\{[^}]+\}|\*`)
	missingPermission  = regexp.MustCompile(`needs the permission ([a-z-]+): (read|write)`)
)

func withoutPermission(name string) map[string]string {
	perms := map[string]string{}
	for k, v := range allWorkflowPermissions {
		perms[k] = v
	}
	delete(perms, name)
	return perms
}

func TestWorkflowToken_EveryAPIRouteIsListedOrRefused(t *testing.T) {
	e := newMetaEnv(t)
	repo := "/api/repos/" + e.owner.name + "/" + e.repoName

	want := map[string]string{}
	for k, v := range workflowTokenAPIRoutes {
		method, path, _ := strings.Cut(k, " ")
		if !strings.HasPrefix(path, "/api/") {
			path = "/api/repos/{owner}/{repo}" + path
		}
		want[method+" "+path] = v
	}

	// No permission at all: a listed route names what it needs, and a closed one says so. Neither runs its handler.
	none := e.workflowToken(t, nil)
	missing := map[string]string{}
	for name := range allWorkflowPermissions {
		missing[name] = e.workflowToken(t, withoutPermission(name))
	}
	seen := map[string]bool{}
	walkErr := chi.Walk(e.h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(pattern, "/api/") || strings.HasPrefix(pattern, "/api/runner/") {
			return nil
		}
		if p := strings.TrimSuffix(pattern, "/"); p != "" {
			pattern = p
		}
		key := method + " " + pattern
		target := strings.Replace(pattern, "/api/repos/{owner}/{repo}", repo, 1)
		target = workflowRouteParam.ReplaceAllString(target, "1")
		needs, listed := want[key]
		seen[key] = true
		if needs == "" && listed {
			return nil
		}
		// Routes with no auth middleware never see the token, so they can't act as the bot.
		rr := e.bearer(method, target, none, "{}")
		if !listed {
			if !strings.HasPrefix(pattern, "/api/auth/") && (rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "can't use this route")) {
				t.Errorf("%s is not listed but answered %d %.100s", key, rr.Code, rr.Body)
			}
			return nil
		}
		var got []string
		for _, need := range strings.Split(needs, ", ") {
			name, _, _ := strings.Cut(need, ":")
			rr := e.bearer(method, target, missing[name], "{}")
			if m := missingPermission.FindStringSubmatch(rr.Body.String()); rr.Code == http.StatusForbidden && m != nil {
				got = append(got, m[1]+": "+m[2])
			}
		}
		if strings.Join(got, ", ") != needs {
			t.Errorf("%s needs %q, want %q (without any: %d %.100s)", key, got, needs, rr.Code, rr.Body)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("%s is listed but not registered", key)
		}
	}
}

func TestWorkflowToken_Levels(t *testing.T) {
	e := newGitMetaEnv(t)
	e.makePrivate(t)
	_, issue := e.seedIssue(t, "issue", "open")
	_, pull := e.seedPull(t, "pull", "open")
	gitPath := "/" + e.owner.name + "/" + e.repoName
	sha := strings.Repeat("a", 40)

	reads := map[string][]string{
		"contents":      {e.path("/branches"), e.path("/commits"), gitPath + "/info/refs?service=git-upload-pack"},
		"issues":        {e.path("/issues/%d", issue), e.path("/labels")},
		"pull-requests": {e.path("/pulls/%d", pull)},
		"statuses":      {e.path("/statuses/%s", sha)},
		"actions":       {e.path("/actions/runs")},
		"packages":      {e.path("/packages")},
	}
	writes := map[string]func(token string) *httptest.ResponseRecorder{
		"contents": func(tok string) *httptest.ResponseRecorder {
			return e.bearer("GET", gitPath+"/info/refs?service=git-receive-pack", tok, "")
		},
		"issues": func(tok string) *httptest.ResponseRecorder {
			return e.bearer("POST", e.path("/issues/%d/comments", issue), tok, `{"body":"from a job"}`)
		},
		"pull-requests": func(tok string) *httptest.ResponseRecorder {
			return e.bearer("POST", e.path("/pulls/%d/comments", pull), tok, `{"body":"from a job"}`)
		},
		"statuses": func(tok string) *httptest.ResponseRecorder {
			return e.bearer("POST", e.path("/statuses/%s", sha), tok, `{"state":"success","context":"job"}`)
		},
	}
	for name, targets := range reads {
		for _, level := range []string{"none", "read", "write"} {
			tok := e.workflowToken(t, map[string]string{name: level})
			want := http.StatusOK
			if level == "none" {
				want = http.StatusForbidden
			}
			for _, target := range targets {
				if rr := e.bearer("GET", target, tok, ""); rr.Code != want {
					t.Errorf("%s: %s GET %s = %d, want %d: %.200s", name, level, target, rr.Code, want, rr.Body)
				}
			}
			if write := writes[name]; write != nil {
				rr := write(tok)
				if ok := rr.Code < 300; ok != (level == "write") {
					t.Errorf("%s: %s write = %d: %.200s", name, level, rr.Code, rr.Body)
				}
			}
		}
	}

	var author string
	if err := e.db.QueryRow(`SELECT u.username FROM comments c JOIN users u ON u.id = c.author_id WHERE c.repo_id = $1 AND c.body = 'from a job' LIMIT 1`, e.repoID).Scan(&author); err != nil || author != "cloudzilla-actions" {
		t.Errorf("comment author = %q, %v; want the bot", author, err)
	}
}

func TestWorkflowToken_StaysInItsRepositoryAndJob(t *testing.T) {
	e := newGitMetaEnv(t)
	e.makePrivate(t)
	other := func(private bool) string {
		name := "other_" + testutil.UniqueSuffix(t)
		if _, err := e.svc.Repo.Create(t.Context(), e.owner.id, e.owner.name, name, "", private, service.RepoInitOptions{AddREADME: true}); err != nil {
			t.Fatal(err)
		}
		return name
	}
	secret, public := other(true), other(false)
	api := func(repo string) string { return "/api/repos/" + e.owner.name + "/" + repo }
	tok, jobID := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.repoID, Permissions: allWorkflowPermissions})

	wantStatus(t, e.bearer("GET", e.path(""), tok, ""), http.StatusOK)
	wantStatus(t, e.bearer("GET", api(secret), tok, ""), http.StatusNotFound)
	wantStatus(t, e.bearer("GET", api(secret)+"/issues", tok, ""), http.StatusNotFound)
	wantStatus(t, e.bearer("GET", "/"+e.owner.name+"/"+secret+"/info/refs?service=git-upload-pack", tok, ""), http.StatusNotFound)
	wantStatus(t, e.bearer("GET", api(public)+"/branches", tok, ""), http.StatusOK)
	wantStatus(t, e.bearer("POST", api(public)+"/issues", tok, `{"title":"x"}`), http.StatusForbidden)
	wantStatus(t, e.bearer("GET", "/"+e.owner.name+"/"+public+"/info/refs?service=git-receive-pack", tok, ""), http.StatusForbidden)
	wantStatus(t, e.bearer("GET", "/"+e.owner.name+"/"+e.repoName, tok, ""), http.StatusForbidden)
	wantStatus(t, e.bearer("PATCH", e.path(""), tok, `{"description":"x"}`), http.StatusForbidden)

	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'success' WHERE id = $1`, jobID)
	wantStatus(t, e.bearer("GET", e.path(""), tok, ""), http.StatusUnauthorized)
	wantStatus(t, e.bearer("GET", api(public), tok, ""), http.StatusUnauthorized)
	req := httptest.NewRequest("GET", "/"+e.owner.name+"/"+public+"/info/refs?service=git-upload-pack", nil)
	req.SetBasicAuth("x", tok)
	rr := serve(e.h, req)
	wantStatus(t, rr, http.StatusUnauthorized)
	if !strings.HasPrefix(rr.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("challenge = %q", rr.Header().Get("WWW-Authenticate"))
	}
}

func TestWorkflowToken_NeverManagesOrGivesAVerdict(t *testing.T) {
	e := newGitMetaEnv(t)
	_, pull := e.seedPull(t, "pull", "open")
	tok := e.workflowToken(t, allWorkflowPermissions)
	reviews := e.path("/pulls/%d/reviews", pull)

	wantStatus(t, e.bearer("POST", reviews, tok, `{"state":"approved"}`), http.StatusUnprocessableEntity)
	wantStatus(t, e.bearer("POST", reviews, tok, `{"state":"changes_requested","body":"no"}`), http.StatusUnprocessableEntity)
	wantStatus(t, e.bearer("POST", reviews, tok, `{"state":"commented","body":"lint found 2 problems"}`), http.StatusCreated)

	var reviewID int64
	if err := e.db.QueryRow(`INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state)
		SELECT id, repo_id, $2, 'w', 'approved' FROM pull_requests WHERE repo_id = $1 RETURNING id`, e.repoID, e.writer.id).Scan(&reviewID); err != nil {
		t.Fatal(err)
	}
	if rr := e.bearer("POST", fmt.Sprintf("%s/%d/dismiss", reviews, reviewID), tok, `{"reason":"x"}`); rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
		t.Errorf("dismiss = %d: %s", rr.Code, rr.Body)
	}
}

func TestWorkflowToken_MergeNeedsContentsWriteToo(t *testing.T) {
	e := newGitMetaEnv(t)
	_, pull := e.seedPull(t, "pull", "open")
	target := e.path("/pulls/%d", pull)

	pullsOnly := e.workflowToken(t, map[string]string{"pull-requests": "write", "contents": "read"})
	wantStatus(t, e.bearer("PATCH", target, pullsOnly, `{"state":"merged"}`), http.StatusForbidden)
	wantStatus(t, e.bearer("PATCH", target, pullsOnly, `{"title":"renamed by a job"}`), http.StatusOK)

	contentsOnly := e.workflowToken(t, map[string]string{"contents": "write"})
	wantStatus(t, e.bearer("PATCH", target, contentsOnly, `{"state":"merged"}`), http.StatusForbidden)
}

func TestWorkflowToken_ForkRunReadsOnlyWhileItsAuthorCan(t *testing.T) {
	e := newGitMetaEnv(t)
	e.makePrivate(t)
	pullID, pull := e.seedPull(t, "from a fork", "open")
	testutil.Exec(t, e.db, `UPDATE pull_requests SET author_id = $2 WHERE id = $1`, pullID, e.outsider.id)
	testutil.Exec(t, e.db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, e.repoID, e.outsider.id)
	tok, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.repoID, Permissions: allWorkflowPermissions, ForkPullID: pullID})
	push := "/" + e.owner.name + "/" + e.repoName + "/info/refs?service=git-receive-pack"

	wantStatus(t, e.bearer("GET", e.path("/branches"), tok, ""), http.StatusOK)
	wantStatus(t, e.bearer("POST", e.path("/pulls/%d/comments", pull), tok, `{"body":"x"}`), http.StatusForbidden)
	wantStatus(t, e.bearer("GET", push, tok, ""), http.StatusForbidden)

	testutil.Exec(t, e.db, `DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2`, e.repoID, e.outsider.id)
	wantStatus(t, e.bearer("GET", e.path("/branches"), tok, ""), http.StatusNotFound)
	wantStatus(t, e.bearer("GET", e.path(""), tok, ""), http.StatusNotFound)
	wantStatus(t, e.bearer("GET", "/"+e.owner.name+"/"+e.repoName+"/info/refs?service=git-upload-pack", tok, ""), http.StatusNotFound)
}

func TestWorkflowToken_BotGetsNoNotifications(t *testing.T) {
	e := newGitMetaEnv(t)
	tok := e.workflowToken(t, map[string]string{"issues": "write"})
	wantStatus(t, e.bearer("POST", e.path("/issues"), tok, `{"title":"nightly build failed"}`), http.StatusCreated)
	var number int
	if err := e.db.QueryRow(`SELECT number FROM issues WHERE repo_id = $1 AND author_id = actions_bot_user_id()`, e.repoID).Scan(&number); err != nil {
		t.Fatalf("the bot's issue: %v", err)
	}

	wantStatus(t, e.bearer("POST", e.path("/issues/%d/comments", number), e.writer.token, `{"body":"looking"}`), http.StatusCreated)

	if err := concurrency.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM notifications WHERE user_id = actions_bot_user_id()`); n != 0 {
		t.Errorf("the bot has %d notifications", n)
	}
}

func TestWorkflowToken_LFSAndGenericPackages(t *testing.T) {
	e := newLFSEnv(t, func(c *config.Config) { c.Packages = config.PackagesConfig{MaxFileBytes: 1 << 20} })
	content, oid := lfsContent(t)
	token := func(level string) string {
		tok, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.priv.ID, Permissions: map[string]string{"contents": level, "packages": level}})
		return basic(tok)
	}
	reader, writer := token("read"), token("write")

	if code, _ := e.batch(t, "priv", reader, "upload", oid, len(content)); code != http.StatusForbidden {
		t.Errorf("upload batch with contents: read = %d", code)
	}
	code, obj := e.batch(t, "priv", writer, "upload", oid, len(content))
	if code != http.StatusOK {
		t.Fatalf("upload batch = %d", code)
	}
	wantStatus(t, e.transfer(t, http.MethodPut, obj, "upload", content), http.StatusOK)
	code, obj = e.batch(t, "priv", reader, "download", oid, len(content))
	if code != http.StatusOK {
		t.Fatalf("download batch = %d", code)
	}
	if rr := e.transfer(t, http.MethodGet, obj, "download", ""); rr.Code != http.StatusOK || rr.Body.String() != content {
		t.Errorf("download = %d %q", rr.Code, rr.Body)
	}

	file := "/" + e.owner + "/priv/packages/generic/tool/1.0/tool.txt"
	upload := "/api/repos" + file
	wantStatus(t, e.do(http.MethodPut, upload, reader, "v1"), http.StatusForbidden)
	wantStatus(t, e.do(http.MethodPut, upload, writer, "v1"), http.StatusCreated)
	if rr := e.do(http.MethodGet, file, reader, ""); rr.Code != http.StatusOK || rr.Body.String() != "v1" {
		t.Errorf("package download = %d %q", rr.Code, rr.Body)
	}
	wantStatus(t, e.do(http.MethodDelete, upload, writer, ""), http.StatusNoContent)
}

func TestWorkflowToken_RateLimitCountsPerJob(t *testing.T) {
	e := newLFSEnv(t, func(c *config.Config) {
		c.RateLimit = config.RateLimitConfig{Enabled: true, Window: time.Hour, Core: config.RateBudget{Authenticated: 2, Anonymous: 2}}
	})
	perms := map[string]string{"issues": "read"}
	first, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.priv.ID, Permissions: perms})
	second, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.priv.ID, Permissions: perms})
	target := "/api/repos/" + e.owner + "/priv/issues"

	var codes []int
	for range 3 {
		codes = append(codes, e.do(http.MethodGet, target, "Bearer "+first, "").Code)
	}
	if !slices.Equal(codes, []int{200, 200, 429}) {
		t.Errorf("one job's requests = %v", codes)
	}
	wantStatus(t, e.do(http.MethodGet, target, "Bearer "+second, ""), http.StatusOK)
}

func TestActionsBot_HiddenFromLookups(t *testing.T) {
	e := newMetaEnv(t)
	wantStatus(t, e.bearer("GET", "/api/users/cloudzilla-actions", e.owner.token, ""), http.StatusNotFound)
	rr := e.bearer("GET", "/search/suggest?q=cloudzilla-act", e.owner.token, "")
	if strings.Contains(rr.Body.String(), "cloudzilla-actions") {
		t.Errorf("search suggests the bot: %.300s", rr.Body)
	}
	if err := e.svc.Repo.AddCollaborator(t.Context(), &model.Repository{ID: e.repoID, OwnerID: e.owner.id}, e.owner.id, "cloudzilla-actions", "admin"); err == nil {
		t.Error("the bot became a collaborator")
	}
	if err := service.ValidateOwnerName("Cloudzilla-Actions"); err == nil {
		t.Error("the bot's name is free to register")
	}
}
