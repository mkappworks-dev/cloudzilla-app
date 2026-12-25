package handler_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *actionsEnv) createEnvironment(t *testing.T, name string) string {
	t.Helper()
	if rr := e.req(http.MethodPost, e.r.path+"/settings/environments", e.r.owner.token, url.Values{"name": {name}}); rr.Code >= 400 || rr.Header().Get("HX-Retarget") != "" {
		t.Fatalf("create %s = %d: %s", name, rr.Code, rr.Body.String())
	}
	return e.r.path + "/settings/environments/" + name
}

func TestCIEnvironments_OnlyAManagerCreatesEditsAndDeletes(t *testing.T) {
	e := newActionsEnv(t)
	for who, token := range map[string]string{"writer": e.writer.token, "reader": e.reader.token} {
		if rr := e.req(http.MethodPost, e.r.path+"/settings/environments", token, url.Values{"name": {"production"}}); rr.Code != http.StatusForbidden {
			t.Errorf("a %s created an environment: %d", who, rr.Code)
		}
	}
	base := e.createEnvironment(t, "production")
	page := e.get(t, base, e.r.owner.token, http.StatusOK)
	mustContain(t, page, "Protection rules", ">main</textarea>", "Required reviewers", "Deployment environment")
	mustNotContain(t, page, "Any writer can read")
	mustContain(t, e.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK), "Only from main", base)

	for _, path := range []string{base, base + "/delete", base + "/secrets", base + "/secrets/KEY/delete"} {
		if rr := e.req(http.MethodPost, path, e.writer.token, url.Values{"name": {"KEY"}, "value": {"v"}, "wait_minutes": {"0"}}); rr.Code != http.StatusForbidden {
			t.Errorf("a writer posted to %s: %d", path, rr.Code)
		}
	}
	e.get(t, base, e.writer.token, http.StatusForbidden)

	dup := e.req(http.MethodPost, e.r.path+"/settings/environments", e.r.owner.token, url.Values{"name": {"Production"}})
	mustContain(t, dup.Body.String(), "already exists")
	bad := e.req(http.MethodPost, e.r.path+"/settings/environments", e.r.owner.token, url.Values{"name": {"../x"}})
	mustContain(t, bad.Body.String(), "An environment name is")

	if rr := e.req(http.MethodPost, base+"/delete", e.r.owner.token, nil); rr.Code >= 400 {
		t.Fatalf("delete = %d", rr.Code)
	}
	e.get(t, base, e.r.owner.token, http.StatusNotFound)
}

func TestCIEnvironments_RulesAreCheckedAndStored(t *testing.T) {
	e := newActionsEnv(t)
	base := e.createEnvironment(t, "production")
	save := func(over url.Values) string {
		form := url.Values{"wait_minutes": {"30"}, "restrict_refs": {"on"}, "branches": {"main\nrelease/*"}, "tags": {"v*"}}
		for k, v := range over {
			form[k] = v
		}
		rr := e.req(http.MethodPost, base, e.r.owner.token, form)
		if rr.Code >= 400 {
			t.Fatalf("save = %d: %s", rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	for want, over := range map[string]url.Values{
		"at least one reviewer":  {"require_review": {"on"}},
		"unknown user or team":   {"require_review": {"on"}, "reviewers": {"nobody-by-this-name"}},
		"is not a team of":       {"reviewers": {"some-org/team"}},
		"0 to 43200 minutes":     {"wait_minutes": {"43201"}},
		"whole number":           {"wait_minutes": {"soon"}},
		"not a valid branch":     {"branches": {"rel[ease"}},
		"at least one branch or": {"branches": {""}, "tags": {""}},
	} {
		mustContain(t, save(over), want)
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.r.id)
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'reader')`, e.reader.id, e.r.id)
	outsider := seedSignedInUser(t, e.db)
	mustContain(t, save(url.Values{"require_review": {"on"}, "reviewers": {outsider.name}}), "read this repository")

	if body := save(url.Values{"require_review": {"on"}, "block_self_approval": {"on"}, "reviewers": {"@" + e.reader.name}}); strings.Contains(body, "alert") {
		t.Fatal(body)
	}
	env, err := e.svcs.CIEnvironment.Get(context.Background(), e.r.id, "PRODUCTION")
	if err != nil {
		t.Fatal(err)
	}
	if !env.RequireReview || !env.BlockSelfApproval || env.AllowAdminBypass || env.WaitMinutes != 30 || len(env.Reviewers) != 1 ||
		len(env.BranchPatterns) != 2 || len(env.TagPatterns) != 1 {
		t.Errorf("stored = %+v", env)
	}

	testutil.Exec(t, e.db, `DELETE FROM ci_environment_reviewers WHERE environment_id = $1`, env.ID)
	if env, _ = e.svcs.CIEnvironment.Get(context.Background(), e.r.id, "production"); !env.RequireReview {
		t.Error("the rule went with its last reviewer")
	}
	mustContain(t, e.get(t, base, e.r.owner.token, http.StatusOK), "nobody can approve")

	save(url.Values{"restrict_refs": {""}})
	mustContain(t, e.get(t, base, e.r.owner.token, http.StatusOK), "Any writer can read this environment")
}

func TestCIEnvironments_SecretsStayApartFromTheRepositorysAndAreNeverSentBack(t *testing.T) {
	e := newActionsEnv(t)
	ctx := context.Background()
	repo, err := e.svcs.Repo.GetByID(ctx, e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	base := e.createEnvironment(t, "production")
	if err := e.svcs.CISecret.Save(ctx, repo, e.r.owner.id, "SHARED", "repo-value"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SHARED", "DEPLOY_KEY"} {
		rr := e.req(http.MethodPost, base+"/secrets", e.r.owner.token, url.Values{"name": {name}, "value": {"env-value"}})
		if rr.Code != http.StatusOK {
			t.Fatalf("save secret = %d: %s", rr.Code, rr.Body.String())
		}
		mustContain(t, rr.Body.String(), name, base+"/secrets/"+name+"/delete")
		mustNotContain(t, rr.Body.String(), "env-value")
	}
	mustNotContain(t, e.get(t, base, e.r.owner.token, http.StatusOK), "env-value")
	settings := e.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK)
	mustNotContain(t, settings, "DEPLOY_KEY", "env-value")
	mustContain(t, settings, "2 secrets")
	if v, err := e.svcs.CISecret.Values(ctx, e.r.id, nil); err != nil || len(v) != 1 || v["SHARED"] != "repo-value" {
		t.Errorf("repository values = %v, %v", v, err)
	}

	env, _ := e.svcs.CIEnvironment.Get(ctx, e.r.id, "production")
	e.req(http.MethodPost, base+"/secrets/SHARED/delete", e.r.owner.token, nil)
	if v, _ := e.svcs.CISecret.Values(ctx, e.r.id, nil); v["SHARED"] != "repo-value" {
		t.Error("deleting an environment's secret deleted the repository's")
	}
	if err := e.svcs.CIEnvironment.Delete(ctx, repo, e.r.owner.id, "production"); err != nil {
		t.Fatal(err)
	}
	if n, err := store.NewCISecretStore(e.db).Count(ctx, store.EnvironmentSecrets(env.ID)); err != nil || n != 0 {
		t.Errorf("%d secrets outlived the environment (%v)", n, err)
	}
	var audited int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'ci_environment.%' AND target_id = $1`, e.r.id).Scan(&audited); err != nil || audited != 5 {
		t.Errorf("audit events = %d, %v; want create, 2 secrets set, 1 deleted, delete", audited, err)
	}
}
