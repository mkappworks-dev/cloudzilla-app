package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const targetRefusal = "isn't allowed for that repository or organization"

func (e forkEnv) targetedToken(t *testing.T, targets ...string) func(method, path, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	signer, signingKey := testutil.NewSigningKey(t)
	soon := time.Now().Add(24 * time.Hour)
	token, _, err := e.svc.AccessToken.Create(context.Background(), e.userID, service.NewToken{
		Name:       "targeted",
		Scopes:     []string{model.ScopeRepoAdmin, model.ScopeRepoWrite},
		ExpiresAt:  &soon,
		SigningKey: signingKey,
		Targets:    targets,
	})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	return func(method, path, contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Authorization", "Bearer "+token)
		testutil.SignHTTPRequest(t, signer, req)
		return serve(e.h, req)
	}
}

func TestTargetLimitedToken_CreatesOnlyInItsOrgs(t *testing.T) {
	smtp, _ := testutil.FakeSMTP(t)
	e := newForkEnv(t, smtp)
	ctx := context.Background()
	if _, err := e.svc.Repo.Create(ctx, e.userID, e.user, "mine", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create target repo: %v", err)
	}
	src, err := e.svc.Repo.Get(ctx, e.owner, "src")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET is_template = TRUE WHERE id = $1`, src.ID)
	named, partly := e.org(t, e.userID), e.org(t, e.userID)
	if _, err := e.svc.Org.CreateRepo(ctx, partly.ID, e.userID, "site", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create org repo: %v", err)
	}
	send := e.targetedToken(t, e.user+"/mine", partly.Name+"/site", named.Name)
	const json, form = "application/json", "application/x-www-form-urlencoded"

	for _, c := range []struct{ name, path, contentType, body string }{
		{"create in own account", "/api/v1/repos", json, `{"name":"new"}`},
		{"create in own account, trailing slash", "/api/v1/repos/", json, `{"name":"new"}`},
		{"create from a template", "/api/v1/repos/from-template", form, fmt.Sprintf("template_repo_id=%d&name=copied", src.ID)},
		{"create in an org named only by a repository", "/api/v1/orgs/" + partly.Name + "/repos", json, `{"name":"new"}`},
	} {
		if rr := send(http.MethodPost, c.path, c.contentType, c.body); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), targetRefusal) {
			t.Errorf("%s: got %d %s, want 403", c.name, rr.Code, rr.Body)
		}
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE owner_name = $1`, e.user); n != 1 {
		t.Errorf("own account has %d repos, want only the target", n)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE owner_name = $1`, partly.Name); n != 1 {
		t.Errorf("the partly targeted org has %d repos, want 1", n)
	}

	if rr := send(http.MethodPost, "/api/v1/orgs/"+named.Name+"/repos", json, `{"name":"new"}`); rr.Code != http.StatusCreated {
		t.Errorf("create in a targeted org: got %d %s, want 201", rr.Code, rr.Body)
	}
	if rr := send(http.MethodGet, "/api/v1/repos", json, ""); rr.Code != http.StatusOK {
		t.Errorf("list repositories: got %d %s, want 200", rr.Code, rr.Body)
	}
}

func TestSessionWithoutTargets_StillCreatesInOwnAccount(t *testing.T) {
	e := newForkEnv(t, config.SMTPConfig{})
	rr := serve(e.h, jsonPost("/api/v1/repos", makeJWT(t, e.userID, e.user), `{"name":"new"}`))
	if rr.Code != http.StatusCreated {
		t.Errorf("got %d %s, want 201", rr.Code, rr.Body)
	}
}

func TestTargetLimitedToken_TransfersOnlyIntoItsOrgs(t *testing.T) {
	smtp, _ := testutil.FakeSMTP(t)
	e := newForkEnv(t, smtp)
	ctx := context.Background()
	if _, err := e.svc.Repo.Create(ctx, e.userID, e.user, "mine", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create target repo: %v", err)
	}
	named, unnamed := e.org(t, e.userID), e.org(t, e.userID)
	if _, err := e.svc.Org.CreateRepo(ctx, unnamed.ID, e.userID, "site", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create org repo: %v", err)
	}
	send := e.targetedToken(t, e.user+"/mine", unnamed.Name+"/site", named.Name)
	transfer := func(repo, newOwner string) *httptest.ResponseRecorder {
		return send(http.MethodPost, "/api/v1/repos/"+repo+"/transfer", "application/x-www-form-urlencoded", url.Values{"new_owner": {newOwner}}.Encode())
	}
	mine := e.user + "/mine"

	for _, c := range []struct{ name, repo, newOwner string }{
		{"to another user", mine, e.owner},
		{"to an untargeted org", mine, unnamed.Name},
		{"to the caller's own account", unnamed.Name + "/site", e.user},
	} {
		if rr := transfer(c.repo, c.newOwner); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), targetRefusal) {
			t.Errorf("%s: got %d %s, want 403", c.name, rr.Code, rr.Body)
		}
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repo_transfers WHERE requester_id = $1`, e.userID); n != 0 {
		t.Errorf("%d transfers offered by refused requests", n)
	}
	for _, repo := range []string{mine, unnamed.Name + "/site"} {
		owner, name, _ := strings.Cut(repo, "/")
		if _, err := e.svc.Repo.Get(ctx, owner, name); err != nil {
			t.Errorf("%s moved: %v", repo, err)
		}
	}

	if rr := transfer(mine, named.Name); rr.Code >= http.StatusBadRequest {
		t.Fatalf("to a targeted org: got %d %s", rr.Code, rr.Body)
	}
	if _, err := e.svc.Repo.Get(ctx, named.Name, "mine"); err != nil {
		t.Errorf("not moved into the targeted org: %v", err)
	}
}

func TestTargetLimitedToken_AUserWhoTookATargetedOrgsNameIsNotCovered(t *testing.T) {
	smtp, _ := testutil.FakeSMTP(t)
	e := newForkEnv(t, smtp)
	ctx := context.Background()
	if _, err := e.svc.Repo.Create(ctx, e.userID, e.user, "mine", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create target repo: %v", err)
	}
	gone := e.org(t, e.userID)
	send := e.targetedToken(t, e.user+"/mine", gone.Name)
	testutil.Exec(t, e.db, `DELETE FROM organizations WHERE id = $1`, gone.ID)
	testutil.Exec(t, e.db, `UPDATE users SET username = $1 WHERE id = $2`, gone.Name, e.ownerID)
	testutil.Exec(t, e.db, `UPDATE repositories SET owner_name = $1 WHERE owner_id = $2`, gone.Name, e.ownerID)

	rr := send(http.MethodPost, "/api/v1/repos/"+e.user+"/mine/transfer", "application/x-www-form-urlencoded", url.Values{"new_owner": {gone.Name}}.Encode())

	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), targetRefusal) {
		t.Errorf("got %d %s, want 403", rr.Code, rr.Body)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repo_transfers WHERE requester_id = $1`, e.userID); n != 0 {
		t.Errorf("%d transfers offered to the user", n)
	}
}

func TestTargetLimitedToken_AStaleOrgTargetCoversNothing(t *testing.T) {
	smtp, _ := testutil.FakeSMTP(t)
	e := newForkEnv(t, smtp)
	ctx := context.Background()
	if _, err := e.svc.Repo.Create(ctx, e.userID, e.user, "mine", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create repo: %v", err)
	}
	gone := e.org(t, e.userID)
	// The stale target is the token's only one: dropping it would leave the token unlimited.
	send := e.targetedToken(t, gone.Name)
	testutil.Exec(t, e.db, `DELETE FROM organizations WHERE id = $1`, gone.ID)
	testutil.Exec(t, e.db, `UPDATE users SET username = $1 WHERE id = $2`, gone.Name, e.ownerID)
	testutil.Exec(t, e.db, `UPDATE repositories SET owner_name = $1 WHERE owner_id = $2`, gone.Name, e.ownerID)

	for _, path := range []string{
		"/api/v1/repos/" + gone.Name + "/src",
		"/api/v1/repos/" + e.user + "/mine",
		"/" + gone.Name + "/src.git/info/refs?service=git-upload-pack",
	} {
		if rr := send(http.MethodGet, path, "application/json", ""); rr.Code != http.StatusForbidden {
			t.Errorf("GET %s: got %d %s, want 403", path, rr.Code, rr.Body)
		}
	}
}

func TestTargetLimitedToken_AReusedNameIsNotCovered(t *testing.T) {
	smtp, _ := testutil.FakeSMTP(t)
	e := newForkEnv(t, smtp)
	ctx := context.Background()
	create := func(name string) {
		t.Helper()
		if _, err := e.svc.Repo.Create(ctx, e.userID, e.user, name, "", false, service.RepoInitOptions{}); err != nil {
			t.Fatalf("create repo: %v", err)
		}
	}
	create("mine")
	create("kept")
	gone := e.org(t, e.userID)
	send := e.targetedToken(t, e.user+"/mine", e.user+"/kept", gone.Name)
	get := func(path string, want int) {
		t.Helper()
		if rr := send(http.MethodGet, path, "application/json", ""); rr.Code != want {
			t.Errorf("GET %s: got %d %s, want %d", path, rr.Code, rr.Body, want)
		}
	}

	testutil.Exec(t, e.db, `DELETE FROM organizations WHERE id = $1`, gone.ID)
	if _, err := e.svc.Org.Create(ctx, e.userID, gone.Name, "", ""); err != nil {
		t.Fatalf("recreate org: %v", err)
	}
	mine, err := e.svc.Repo.Get(ctx, e.user, "mine")
	if err != nil {
		t.Fatalf("get repo: %v", err)
	}
	if err := e.svc.Repo.RenameRepo(ctx, mine, e.userID, "moved"); err != nil {
		t.Fatalf("rename repo: %v", err)
	}
	create("mine")

	get("/api/v1/repos/"+e.user+"/mine", http.StatusForbidden)
	get("/api/v1/orgs/"+gone.Name, http.StatusForbidden)
	get("/"+e.user+"/mine.git/info/refs?service=git-upload-pack", http.StatusForbidden)
	get("/api/v1/repos/"+e.user+"/kept", http.StatusOK)
}
