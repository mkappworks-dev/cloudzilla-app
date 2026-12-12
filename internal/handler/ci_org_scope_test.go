package handler_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// orgScopeEnv is a runnerEnv whose pushed repo can be moved under organizations, with a secret key set.
type orgScopeEnv struct {
	*runnerEnv
	repo *model.Repository
}

func newOrgScopeEnv(t *testing.T) *orgScopeEnv {
	t.Helper()
	e := &orgScopeEnv{runnerEnv: newRunnerEnvWith(t, withSecretKey)}
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.svcs.WithStorage(backend)
	if e.repo, err = e.svcs.Repo.GetByID(context.Background(), e.r.id); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *orgScopeEnv) newOrg(t *testing.T) *model.Organization {
	t.Helper()
	org, err := e.svcs.Org.Create(context.Background(), e.r.owner.id, "testorg_"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, org.ID)
	return org
}

// moveRepo makes the env's repo belong to orgID in the database only; the git storage path is untouched.
func (e *orgScopeEnv) moveRepo(t *testing.T, orgID int64) {
	t.Helper()
	testutil.Exec(t, e.db, `UPDATE repositories SET org_id = $1, owner_id = NULL WHERE id = $2`, orgID, e.r.id)
}

func (e *orgScopeEnv) orgRunner(t *testing.T, orgID int64) string {
	t.Helper()
	reg, err := e.svcs.CIRunner.CreateOrgRegistrationToken(context.Background(), orgID, e.r.owner.id)
	if err != nil {
		t.Fatal(err)
	}
	rr := e.call(t, http.MethodPost, "/api/runner/register", reg, runnerapi.RegisterRequest{Name: "orgfake", Labels: []string{e.label}})
	wantCode(t, rr, http.StatusCreated)
	return decodeBody[runnerapi.RegisterResponse](t, rr).Token
}

func (e *orgScopeEnv) values(t *testing.T) map[string]string {
	t.Helper()
	v, err := e.svcs.CISecret.Values(context.Background(), e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOrgCISecret_RepoSecretOverridesOrgSecretOfTheSameName(t *testing.T) {
	e := newOrgScopeEnv(t)
	ctx := context.Background()
	org := e.newOrg(t)
	e.moveRepo(t, org.ID)
	owner := e.r.owner.id
	for name, val := range map[string]string{"SHARED": "org-shared", "ORG_ONLY": "org-only"} {
		if err := e.svcs.CISecret.SaveOrg(ctx, org.ID, owner, name, val); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svcs.CISecret.Save(ctx, e.repo, owner, "SHARED", "repo-shared"); err != nil {
		t.Fatal(err)
	}

	spec := e.claim(t, e.orgRunner(t, org.ID))
	if spec == nil {
		t.Fatal("the org's runner claimed nothing")
	}
	if spec.Secrets["SHARED"] != "repo-shared" || spec.Secrets["ORG_ONLY"] != "org-only" || len(spec.Secrets) != 2 {
		t.Fatalf("claim secrets = %v", spec.Secrets)
	}
}

func TestOrgCISecret_DoesNotReachAnotherOrgsOrAUsersRepo(t *testing.T) {
	e := newOrgScopeEnv(t)
	ctx := context.Background()
	mine, other := e.newOrg(t), e.newOrg(t)
	if err := e.svcs.CISecret.SaveOrg(ctx, mine.ID, e.r.owner.id, "ORG_ONLY", "org-only"); err != nil {
		t.Fatal(err)
	}
	if got := e.values(t); len(got) != 0 {
		t.Errorf("a user's repo got org secrets: %v", got)
	}
	e.moveRepo(t, other.ID)
	if got := e.values(t); len(got) != 0 {
		t.Errorf("a repo of another org got secrets: %v", got)
	}
	if inh, err := e.svcs.CISecret.ListInherited(ctx, e.r.id); err != nil || len(inh) != 0 {
		t.Errorf("inherited secrets of another org's repo = %v (%v)", inh, err)
	}
	e.moveRepo(t, mine.ID)
	if got := e.values(t); got["ORG_ONLY"] != "org-only" {
		t.Errorf("the owning org's secret is missing: %v", got)
	}
}

func TestOrgCISecret_IsWithheldFromAForkRunLikeARepoSecret(t *testing.T) {
	e := newOrgScopeEnv(t)
	ctx := context.Background()
	org := e.newOrg(t)
	e.moveRepo(t, org.ID)
	if err := e.svcs.CISecret.SaveOrg(ctx, org.ID, e.r.owner.id, "ORG_ONLY", "org-only"); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.CISecret.Save(ctx, e.repo, e.r.owner.id, "REPO_ONLY", "repo-only"); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET no_secrets = true WHERE repo_id = $1`, e.r.id)
	spec := e.claim(t, e.orgRunner(t, org.ID))
	if spec == nil {
		t.Fatal("nothing claimed")
	}
	if len(spec.Secrets) != 0 {
		t.Fatalf("a fork run's claim carries secrets: %v", spec.Secrets)
	}
}

func TestOrgRunner_ClaimsOnlyJobsOfItsOwnOrgsRepos(t *testing.T) {
	e := newOrgScopeEnv(t)
	mine, other := e.newOrg(t), e.newOrg(t)

	if spec := e.claim(t, e.orgRunner(t, mine.ID)); spec != nil {
		t.Fatalf("an org runner claimed a user repo's Job %q", spec.Name)
	}
	e.moveRepo(t, other.ID)
	if spec := e.claim(t, e.orgRunner(t, mine.ID)); spec != nil {
		t.Fatalf("an org runner claimed another org's Job %q", spec.Name)
	}
	e.moveRepo(t, mine.ID)
	if spec := e.claim(t, e.orgRunner(t, mine.ID)); spec == nil || spec.Name != "test" {
		t.Fatalf("an org runner's claim of its own org's Job = %+v", spec)
	}
}

func TestOrgRunner_DiesWithItsOrganization(t *testing.T) {
	e := newOrgScopeEnv(t)
	org := e.newOrg(t)
	e.orgRunner(t, org.ID)
	testutil.Exec(t, e.db, `DELETE FROM organizations WHERE id = $1`, org.ID)
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM ci_runners WHERE org_id = $1`, org.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("org runners left after the org is deleted: %d (%v)", n, err)
	}
}
