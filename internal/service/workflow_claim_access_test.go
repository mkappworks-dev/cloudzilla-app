package service_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestClaim_OfAForkRunWithAPrivateAction(t *testing.T) {
	const permission = `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`
	ownedByOrg := func(e *ciEnv, action *model.Repository, author ciUser, role string) {
		var org int64
		if err := e.db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, "org"+testutil.UniqueSuffix(e.t)).Scan(&org); err != nil {
			e.t.Fatal(err)
		}
		e.exec(`INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, $3)`, org, author.id, role)
		e.exec(`UPDATE repositories SET owner_id = NULL, org_id = $1 WHERE id IN ($2, $3)`, org, e.repo.ID, action.ID)
	}
	for _, c := range []struct {
		name   string
		access func(*ciEnv, *model.Repository, ciUser)
		// Makes the check fail, and lets it work again.
		breaks, mends string
		reads         bool
	}{
		{"by a reader whose role can't be read", func(e *ciEnv, action *model.Repository, author ciUser) { e.exec(permission, action.ID, author.id) },
			`ALTER TABLE team_repos RENAME TO team_repos_gone`, `ALTER TABLE team_repos_gone RENAME TO team_repos`, true},
		{"by an organization owner whose membership can't be read", func(e *ciEnv, action *model.Repository, author ciUser) { ownedByOrg(e, action, author, "owner") },
			`ALTER TABLE org_members RENAME COLUMN synced TO synced_gone`, `ALTER TABLE org_members RENAME COLUMN synced_gone TO synced`, true},
		{"by somebody without access whose role can't be read", func(*ciEnv, *model.Repository, ciUser) {},
			`ALTER TABLE team_repos RENAME TO team_repos_gone`, `ALTER TABLE team_repos_gone RENAME TO team_repos`, false},
		{"by an organization member without access", func(e *ciEnv, action *model.Repository, author ciUser) { ownedByOrg(e, action, author, "member") }, "", "", false},
		{"by somebody without access", func(*ciEnv, *model.Repository, ciUser) {}, "", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newPoolEnv(t)
			e.setPrivate(e.repo, true)
			action := e.ownedRepo(e.owner)
			e.setPrivate(action, true)
			e.exec(`UPDATE repositories SET share_ci_sources = true WHERE id = $1`, action.ID)
			sha := e.commit(action, "main", map[string]string{"action.yml": echoAction})
			e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: usesWorkflow(action.OwnerName + "/" + action.Name + "@" + sha.String())}), e.owner.id)
			runner, author := e.poolRunner("r1"), e.user()
			var pull int64
			if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, head_branch, base_branch) VALUES ($1, 1, $2, 't', 'x', 'main') RETURNING id`,
				e.repo.ID, author.id).Scan(&pull); err != nil {
				t.Fatal(err)
			}
			e.exec(`UPDATE workflow_runs SET no_secrets = true, pull_request_id = $2 WHERE repo_id = $1`, e.repo.ID, pull)
			c.access(e, action, author)

			claim := func() (*runnerapi.JobSpec, error) {
				return e.svcs.CIRunner.Claim(testCtx, runner, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol})
			}
			if c.breaks != "" {
				e.exec(c.breaks)
				spec, err := claim()
				if spec != nil || err == nil {
					t.Errorf("claim while the check fails = %+v (%v), want an error", spec, err)
				}
				if job := e.job(e.onlyRun(), "test"); job.Status != model.CIStatusQueued {
					t.Errorf("the job is %s %q, want it queued", job.Status, job.Message)
				}
				e.exec(c.mends)
			}
			spec, err := claim()
			if err != nil || (spec != nil) != c.reads {
				t.Errorf("claim = %+v (%v), want a job: %v", spec, err, c.reads)
			}
			if job := e.job(e.onlyRun(), "test"); !c.reads && (job.Status != model.CIStatusFailure || !strings.Contains(job.Message, "that this one may use")) {
				t.Errorf("the job is %s %q, want it failed as not found", job.Status, job.Message)
			}
		})
	}
}
