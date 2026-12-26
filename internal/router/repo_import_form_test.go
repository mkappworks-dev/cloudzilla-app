package router_test

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const secretImportToken = "ghp_neverShowThis"

func importForm(change url.Values) url.Values {
	form := url.Values{"clone_url": {"https://git.example.com/a/b.git"}, "name": {"from-form"}, "visibility": {"private"}}
	for k, v := range change {
		form[k] = v
	}
	return form
}

type seededImport struct {
	id, owner, name string
	repo            int64
}

func (s seededImport) path() string { return "/repos/import/" + s.id }

func seedImport(t *testing.T, db *sql.DB, userID int64, owner, set string) seededImport {
	t.Helper()
	repo := testutil.SeedRepo(t, db, userID, owner, testutil.UniqueSuffix(t))
	s := seededImport{id: "job" + testutil.UniqueSuffix(t), owner: owner, repo: repo}
	if err := db.QueryRow(`SELECT name FROM repositories WHERE id = $1`, repo).Scan(&s.name); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO imports (id, user_id, repo_id, source_url, owner_name, name, provider, with_issues, with_pulls, stage)
		VALUES ($1, $2, $3, 'https://github.com/a/b.git', $4, $5, 'github', TRUE, TRUE, 'comments')`, s.id, userID, repo, owner, s.name)
	testutil.Exec(t, db, `UPDATE imports SET `+set+` WHERE id = $1`, s.id)
	return s
}

func TestImportRoutes_RefuseTokens(t *testing.T) {
	h, svc, db := newImportRouter(t, false)
	uid, uname, _ := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'paused'`)
	pat, _, err := svc.AccessToken.Create(t.Context(), uid, service.NewToken{Name: "all", Scopes: []string{model.ScopeRepoRead, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite}})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/repos/import"},
		{http.MethodPost, "/repos/import"},
		{http.MethodGet, job.path()},
		{http.MethodPost, job.path() + "/cancel"},
		{http.MethodPost, job.path() + "/retry"},
		{http.MethodPost, "/settings/imported/1/claim"},
		{http.MethodPost, "/settings/imported/1/dismiss"},
		{http.MethodPost, "/settings/imported/1/undo"},
		{http.MethodPost, "/api/v1/imports"},
		{http.MethodGet, "/api/v1/imports/" + job.id},
		{http.MethodPost, "/api/v1/imports/" + job.id + "/cancel"},
		{http.MethodPost, "/api/v1/imports/" + job.id + "/retry"},
		{http.MethodPost, "/api/imports/" + job.id + "/retry"},
	} {
		req := browserRequest(route.method, route.path, "", url.Values{})
		req.Header.Set("Authorization", "Bearer "+pat)
		if rr := serve(h, req); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "insufficient_scope") {
			t.Errorf("%s %s with a token = %d", route.method, route.path, rr.Code)
		}
	}
}

func TestImportForm_Refusals(t *testing.T) {
	h, _, db := newImportRouterWith(t, false, routerMirrorsOn)
	_, _, jwt := importUser(t, db)
	for _, tc := range []struct {
		name string
		form url.Values
		want error
	}{
		{"no token", url.Values{"issues": {"1"}, "provider": {"github"}}, service.ErrImportTokenRequired},
		{"unknown host", url.Values{"pulls": {"1"}, "auth_token": {secretImportToken}}, service.ErrImportProviderUnknown},
		{"with a mirror", url.Values{"wiki": {"1"}, "mirror": {"on"}, "auth_token": {secretImportToken}, "provider": {"gitlab"}}, service.ErrImportMirrorMetadata},
		{"discussions from GitLab", url.Values{"discussions": {"1"}, "auth_token": {secretImportToken}, "provider": {"gitlab"}}, service.ErrImportDiscussions},
		{"packages from GitHub Enterprise", url.Values{"packages": {"1"}, "auth_token": {secretImportToken}, "provider": {"github"}}, service.ErrImportPackages},
		{"plain http", url.Values{"issues": {"1"}, "clone_url": {"http://git.example.com/a/b"}, "auth_token": {secretImportToken}, "provider": {"gitlab"}}, service.ErrImportInsecureToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := importForm(tc.form)
			rr := serve(h, browserRequest(http.MethodPost, "/repos/import", jwt, form))
			body := rr.Body.String()
			if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(strings.ReplaceAll(body, "&#39;", "'"), tc.want.Error()[1:]) {
				t.Errorf("without JavaScript = %d, want 422 saying %q", rr.Code, tc.want)
			}
			if !strings.Contains(body, `value="`+form.Get("clone_url")+`"`) || !strings.Contains(body, `value="from-form"`) {
				t.Error("the entries are gone")
			}
			if strings.Contains(body, secretImportToken) {
				t.Error("the page shows the token")
			}

			req := browserRequest(http.MethodPost, "/repos/import", jwt, form)
			req.Header.Set("HX-Request", "true")
			rr = serve(h, req)
			if rr.Code != http.StatusOK || rr.Header().Get("HX-Retarget") != "#import-form-error" || rr.Header().Get("HX-Redirect") != "" {
				t.Errorf("with htmx = %d, retarget %q", rr.Code, rr.Header().Get("HX-Retarget"))
			}
		})
	}
}

func TestImportForm_StartsAnImport(t *testing.T) {
	h, svc, db := newImportRouter(t, false)
	uid, _, jwt := importUser(t, db)
	form := importForm(url.Values{"clone_url": {"http://127.0.0.1:1/x.git"}, "description": {"copied"}})
	rr := serve(h, browserRequest(http.MethodPost, "/repos/import", jwt, form))
	to := rr.Header().Get("Location")
	if rr.Code != http.StatusSeeOther || !strings.HasPrefix(to, "/repos/import/") {
		t.Fatalf("form = %d, Location %q", rr.Code, to)
	}
	job := waitRouterImport(t, svc, uid, strings.TrimPrefix(to, "/repos/import/"))
	if !job.Private || job.Description != "copied" || job.HasMetadata() {
		t.Errorf("job = %+v", job)
	}

	form.Set("name", "second")
	req := browserRequest(http.MethodPost, "/repos/import", jwt, form)
	req.Header.Set("HX-Request", "true")
	rr = serve(h, req)
	to = rr.Header().Get("HX-Redirect")
	if !strings.HasPrefix(to, "/repos/import/") {
		t.Fatalf("htmx form = %d, HX-Redirect %q", rr.Code, to)
	}
	waitRouterImport(t, svc, uid, strings.TrimPrefix(to, "/repos/import/"))
}

func TestImportStatusPage_WhoMaySeeIt(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	adminID, _, adminJWT := importUser(t, db)
	writerID, _, writerJWT := importUser(t, db)
	_, _, strangerJWT := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'paused', error = 'GitHub refused the token.'`)
	testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'admin'), ($1, $3, 'writer')`, job.repo, adminID, writerID)

	for _, who := range []struct {
		name, jwt string
		want      int
	}{{"importer", jwt, 200}, {"admin", adminJWT, 200}, {"writer", writerJWT, 404}, {"stranger", strangerJWT, 404}} {
		if rr := serve(h, browserRequest(http.MethodGet, job.path(), who.jwt, nil)); rr.Code != who.want {
			t.Errorf("%s: page = %d, want %d", who.name, rr.Code, who.want)
		}
		repo := serve(h, browserRequest(http.MethodGet, "/"+job.owner+"/"+job.name, who.jwt, nil)).Body.String()
		if !strings.Contains(repo, "Some issues and pull requests may be missing.") {
			t.Errorf("%s: the repository has no banner", who.name)
		}
		if got := strings.Contains(repo, job.path()); got != (who.want == 200) {
			t.Errorf("%s: banner links to the import = %v", who.name, got)
		}
	}
	for _, action := range []string{"/cancel", "/retry"} {
		if rr := serve(h, browserRequest(http.MethodPost, job.path()+action, strangerJWT, url.Values{"auth_token": {"t"}})); rr.Code != http.StatusNotFound {
			t.Errorf("stranger%s = %d, want 404", action, rr.Code)
		}
	}

	if rr := serve(h, browserRequest(http.MethodPost, job.path()+"/cancel", jwt, url.Values{})); rr.Code != http.StatusSeeOther {
		t.Errorf("cancel = %d", rr.Code)
	}
	if repo := serve(h, browserRequest(http.MethodGet, "/"+job.owner+"/"+job.name, jwt, nil)).Body.String(); strings.Contains(repo, "may be missing") {
		t.Error("the banner outlives the import")
	}
}

func TestImportStatusPage_Report(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'done', stage = 'people'`)
	testutil.Exec(t, db, `INSERT INTO import_items (repo_id, kind, source_key, state, reason, source_url) VALUES
		($1, 'issue', '1', 'done', '', ''), ($1, 'issue', '2', 'problem', 'It couldn''t be saved here.', 'https://github.com/a/b/issues/2'),
		($1, 'comment', '9', 'left_out', 'An internal note.', '')`, job.repo)

	rr := serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil))
	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("a finished import with options = %d, want its report", rr.Code)
	}
	for _, want := range []string{"1 thing didn&#39;t arrive", `href="https://github.com/a/b/issues/2"`, "Issue #2", "An internal note.", "Fetch what is missing", `name="auth_token"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the report lacks %s", want)
		}
	}
	rr = serve(h, browserRequest(http.MethodPost, job.path()+"/retry", jwt, url.Values{}))
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "Enter a token") {
		t.Errorf("retry without a token = %d", rr.Code)
	}
}

func TestAccountRepos_ListsImportsToGoBackTo(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	_, _, otherJWT := importUser(t, db)
	page := func(jwt string) string {
		return serve(h, browserRequest(http.MethodGet, "/repos", jwt, nil)).Body.String()
	}
	if strings.Contains(page(jwt), `id="imports-menu"`) {
		t.Error("an empty imports menu")
	}
	running := seedImport(t, db, uid, uname, `status = 'running'`)
	partly := seedImport(t, db, uid, uname, `status = 'done', finished_at = NOW()`)
	testutil.Exec(t, db, `INSERT INTO import_items (repo_id, kind, source_key, state) VALUES ($1, 'image', 'x', 'problem')`, partly.repo)
	body := page(jwt)
	for _, want := range []string{`href="` + running.path() + `"`, "Importing comments · from github.com", `href="` + partly.path() + `"`, "Complete, but 1 thing didn&#39;t arrive", "2 imports"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if strings.Contains(page(otherJWT), running.path()) {
		t.Error("someone else sees the import")
	}
	for _, job := range []seededImport{running, partly} {
		serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil))
	}
	body = page(jwt)
	if strings.Contains(body, partly.path()) {
		t.Error("an import whose result was read is still listed")
	}
	if !strings.Contains(body, running.path()) || !strings.Contains(body, "1 import running") {
		t.Error("a running import went away after a visit")
	}
	link := `href="` + partly.path() + `"`
	repo := func(jwt string) string {
		return serve(h, browserRequest(http.MethodGet, "/"+partly.owner+"/"+partly.name, jwt, nil)).Body.String()
	}
	if !strings.Contains(repo(jwt), link) {
		t.Error("the repository doesn't link to its import")
	}
	if strings.Contains(repo(otherJWT), link) {
		t.Error("a reader sees the link to the import")
	}
}

func TestImportStatusPage_StartAndDuration(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'done', started_at = '2026-01-02 10:00+00', finished_at = '2026-01-02 11:05+00'`)
	body := serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil)).Body.String()
	for _, want := range []string{"Jan 2, 2026 10:00 UTC", "1h 05m"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func TestImportStatusPage_AsksBeforePublishingAPrivateSource(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'paused', private = FALSE, source_private = TRUE`)
	if body := serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil)).Body.String(); !strings.Contains(body, `name="public_confirmed"`) {
		t.Error("the retry doesn't ask to publish a private source")
	}
}

func TestImportStatusPage_WaitingAndStopping(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'waiting', lease_until = NOW() + INTERVAL '1 hour', resume_at = '2030-01-02 14:32+00'`)
	poll := func() (string, http.Header) {
		req := browserRequest(http.MethodGet, job.path(), jwt, nil)
		req.Header.Set("HX-Request", "true")
		rr := serve(h, req)
		return rr.Body.String(), rr.Header()
	}
	body, head := poll()
	if !strings.Contains(body, "Waiting for GitHub until") || !strings.Contains(body, "14:32 UTC") || !strings.Contains(body, "every 2s") {
		t.Errorf("waiting panel: %s", body)
	}
	if head.Get("HX-Refresh") != "" {
		t.Error("a waiting import reloads the page")
	}
	testutil.Exec(t, db, `UPDATE imports SET status = 'paused' WHERE id = $1`, job.id)
	if _, head = poll(); head.Get("HX-Refresh") != "true" {
		t.Error("the page doesn't reload when the import stops")
	}
}

func TestImportedNames_ClaimOnTheSettingsPage(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	_, _, otherJWT := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'done'`)
	var offer int64
	if err := db.QueryRow(`INSERT INTO imported_authors (repo_id, host, account_id, login, offered_to) VALUES ($1, 'github.com', '7', 'octo', $2) RETURNING id`, job.repo, uid).Scan(&offer); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO issues (repo_id, author_id, imported_author_id, number, title) VALUES ($1, ghost_user_id(), $2, 4, 'Imported words')`, job.repo, offer)
	settings := func() string { return serve(h, browserRequest(http.MethodGet, "/settings", jwt, nil)).Body.String() }
	issue := func(jwt string) string {
		return serve(h, browserRequest(http.MethodGet, "/"+job.owner+"/"+job.name+"/issues/4", jwt, nil)).Body.String()
	}
	act := func(jwt, action string) int {
		return serve(h, browserRequest(http.MethodPost, "/settings/imported/"+strconv.FormatInt(offer, 10)+"/"+action, jwt, url.Values{})).Code
	}

	if page := settings(); !strings.Contains(page, "Imported contributions") || !strings.Contains(page, "Imported words") {
		t.Error("the settings page doesn't offer the name")
	}
	if !strings.Contains(issue(jwt), "This may be you") {
		t.Error("the issue doesn't tell who may claim it")
	}
	if page := issue(otherJWT); !strings.Contains(page, "imported from github.com") || strings.Contains(page, "This may be you") {
		t.Error("the offer shows to others")
	}
	if code := act(otherJWT, "claim"); code != http.StatusNotFound {
		t.Errorf("someone else's claim = %d, want 404", code)
	}
	if code := act(jwt, "claim"); code != http.StatusSeeOther {
		t.Fatalf("claim = %d", code)
	}
	if page := issue(jwt); !strings.Contains(page, "imported from github.com · octo") || strings.Contains(page, "This may be you") {
		t.Error("the issue doesn't show the claim")
	}
	if !strings.Contains(settings(), "/undo") {
		t.Error("a claim can't be undone")
	}
	if code := act(jwt, "undo"); code != http.StatusSeeOther {
		t.Errorf("undo = %d", code)
	}
	if code := act(jwt, "dismiss"); code != http.StatusSeeOther {
		t.Errorf("dismiss = %d", code)
	}
	if strings.Contains(settings(), "Imported contributions") {
		t.Error("an empty section stays")
	}
	var audited int
	for deadline := time.Now().Add(5 * time.Second); audited < 2 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND action IN ('repo.import.claim', 'repo.import.unclaim')`, uid).Scan(&audited)
	}
	if audited != 2 {
		t.Errorf("audit entries = %d, want 2", audited)
	}
}

func TestImportStatus_Packages(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	page := func(job seededImport) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil)).Body.String(), "&#39;", "'")), " ")
	}
	github := seedImport(t, db, uid, uname, `status = 'paused', with_packages = TRUE, stage = 'images', source_private = TRUE, private = FALSE`)
	testutil.Exec(t, db, `UPDATE repositories SET private = FALSE WHERE id = $1`, github.repo)
	testutil.Exec(t, db, `INSERT INTO import_items (repo_id, kind, source_key, state, reason) VALUES ($1, 'package_tag', 'worker:v1', 'done', ''),
		($1, 'package_tag', 'worker:v2', 'problem', 'Lost'), ($1, 'package', 'tool', 'problem', 'Taken'), ($1, 'package', 'list:npm', 'problem', 'Refused'),
		($1, 'package', 'maven:a', 'left_out', 'Maven packages aren''t imported.'), ($1, 'package_limit', '*', 'problem', 'Full'), ($1, 'package_link', 'worker', 'done', '')`, github.repo)
	body := page(github)
	for _, want := range []string{"Image tags", "Image tag worker:v2", "Package tool", "Package limit", "Maven packages aren't imported.", "scopes=repo,read:packages", github.name + " and its packages.", "1 missing"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page doesn't say %q", want)
		}
	}
	for _, not := range []string{"list:npm", "Package files", "package_link", "a new fine-grained token"} {
		if strings.Contains(body, not) {
			t.Errorf("the page says %q", not)
		}
	}
	for packages, want := range map[string]bool{"TRUE": true, "FALSE": false} {
		body := page(seedImport(t, db, uid, uname, `status = 'paused', provider = 'gitlab', source_url = 'https://gitlab.com/a/b', with_packages = `+packages))
		if strings.Contains(body, "read_registry") != want || strings.Contains(body, "Package files") != want {
			t.Errorf("GitLab with packages %s: read_registry shown is %v", packages, !want)
		}
	}
}

func TestImportStatus_Totals(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'running', lease_until = NOW() + INTERVAL '1 hour', stage = 'pulls', totals = '{"issue": 1, "pull": 1200}'`)
	testutil.Exec(t, db, `INSERT INTO import_items (repo_id, kind, source_key, state) SELECT $1, 'pull', n::text, 'done' FROM generate_series(1, 300) n`, job.repo)
	body := strings.Join(strings.Fields(serve(h, browserRequest(http.MethodGet, job.path(), jwt, nil)).Body.String()), " ")
	for _, want := range []string{`300 <span class="text-muted-foreground">of 1,200</span>`, "width:25%"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page doesn't say %q", want)
		}
	}
	if strings.Contains(body, "of 1</span>") {
		t.Error("a done row still has its total")
	}
}
