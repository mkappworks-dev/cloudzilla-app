package router_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// orgCIEnv is r2Env plus an organization its owner owns, with the writer as a plain member, owning one repo.
type orgCIEnv struct {
	r2Env
	org  *model.Organization
	repo *model.Repository
}

func newOrgCIEnv(t *testing.T) orgCIEnv {
	t.Helper()
	e := orgCIEnv{r2Env: newR2Env(t)}
	ctx := context.Background()
	org, err := e.svc.Org.Create(ctx, e.owner.id, "testorg_"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, org.ID)
	if err := e.svc.Org.AddMember(ctx, org.ID, e.owner.id, e.writer.id, model.OrgRoleMember); err != nil {
		t.Fatal(err)
	}
	repo, err := e.svc.Org.CreateRepo(ctx, org.ID, e.owner.id, "svc", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	e.org, e.repo = org, repo
	return e
}

func (e orgCIEnv) base() string { return "/orgs/" + e.org.Name + "/settings" }

func TestOrgCISettings_OnlyOwnersReachIt(t *testing.T) {
	e := newOrgCIEnv(t)
	page := e.form(t, http.MethodGet, e.base(), e.owner.token, nil, false)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `id="secrets-card"`) || !strings.Contains(page.Body.String(), `id="runners-card"`) {
		t.Fatalf("owner page: %d, CI cards missing", page.Code)
	}
	for _, p := range []struct {
		path string
		form url.Values
	}{
		{"/secrets", url.Values{"name": {"TOKEN"}, "value": {"v"}}},
		{"/secrets/TOKEN/delete", nil},
		{"/runners/tokens", url.Values{"labels": {"linux"}}},
		{"/runners/1/revoke", nil},
	} {
		for who, tok := range map[string]string{"member": e.writer.token, "outsider": e.outsider.token} {
			if rr := e.form(t, http.MethodPost, e.base()+p.path, tok, p.form, true); rr.Code != http.StatusForbidden {
				t.Errorf("%s POST %s = %d, want 403", who, p.path, rr.Code)
			}
		}
	}
	if rr := e.form(t, http.MethodGet, e.base(), e.writer.token, nil, false); strings.Contains(rr.Body.String(), `id="secrets-card"`) {
		t.Error("a member's settings response carries the secrets card")
	}
}

func TestOrgRunners_OwnerRegistersAndRevokesOrgScopedRunner(t *testing.T) {
	e := newOrgCIEnv(t)
	label := "org" + testutil.UniqueSuffix(t)
	rr := e.form(t, http.MethodPost, e.base()+"/runners/tokens", e.owner.token, url.Values{"labels": {label}}, true)
	reg := registrationTokenRe.FindString(rr.Body.String())
	if rr.Code != http.StatusOK || reg == "" {
		t.Fatalf("token: %d %s", rr.Code, rr.Body.String())
	}
	runnerToken := registerRunnerWith(t, e.r2Env, reg, label)

	var id, orgID int64
	var scope string
	if err := e.db.QueryRow(`SELECT id, scope, org_id FROM ci_runners WHERE name = $1`, "host-"+label).Scan(&id, &scope, &orgID); err != nil {
		t.Fatal(err)
	}
	if scope != "organization" || orgID != e.org.ID {
		t.Fatalf("runner scope = %s org %d, want organization %d", scope, orgID, e.org.ID)
	}
	if page := e.form(t, http.MethodGet, e.base(), e.owner.token, nil, false); !strings.Contains(page.Body.String(), "host-"+label) {
		t.Error("the org runner is not listed in org settings")
	}
	// A repo's own settings revoke route must not reach an org runner.
	repoRevoke := "/" + e.org.Name + "/svc/settings/runners/" + strconv.FormatInt(id, 10) + "/revoke"
	if rr := e.form(t, http.MethodPost, repoRevoke, e.owner.token, nil, true); rr.Code != http.StatusNotFound {
		t.Errorf("repo revoke of an org runner = %d, want 404", rr.Code)
	}
	rr = e.form(t, http.MethodPost, e.base()+"/runners/"+strconv.FormatInt(id, 10)+"/revoke", e.owner.token, nil, true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Revoked") {
		t.Fatalf("revoke: %d %s", rr.Code, rr.Body.String())
	}
	if code := runnerClaimCode(e.r2Env, runnerToken); code != http.StatusUnauthorized {
		t.Errorf("revoked runner claim = %d, want 401", code)
	}
}

func TestRepoSettings_ListsInheritedOrgSecretsByNameOnly(t *testing.T) {
	e := newOrgCIEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO ci_secrets (org_id, name, value_enc) VALUES ($1, 'ORG_DEPLOY', '\x00')`, e.org.ID)
	page := e.form(t, http.MethodGet, "/"+e.org.Name+"/svc/settings", e.owner.token, nil, false)
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "ORG_DEPLOY") || !strings.Contains(body, "from organization") {
		t.Fatalf("repo settings lacks the inherited secret: %d", page.Code)
	}
	// A user's repo of the same owner never shows the org's secret.
	own := e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/settings", e.owner.token, nil, false)
	if strings.Contains(own.Body.String(), "ORG_DEPLOY") {
		t.Error("a user repo lists an organization's secret")
	}
}
