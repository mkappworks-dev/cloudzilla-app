package service_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const permissionsWorkflow = `on: [push, pull_request, workflow_dispatch]
permissions: write-all
jobs:
  all:
    runs-on: linux
    steps: [{run: a}]
  some:
    runs-on: linux
    permissions: {issues: write, contents: none}
    steps: [{run: a}]
`

func (e *ciEnv) runner() *model.CIRunner {
	e.t.Helper()
	reg, err := e.svcs.CIRunner.CreateRegistrationToken(testCtx, e.repo, e.owner.id)
	if err != nil {
		e.t.Fatal(err)
	}
	r, _, err := e.svcs.CIRunner.Register(testCtx, reg, "r1", []string{"linux"}, "test")
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *ciEnv) claim(r *model.CIRunner, protocol int) *runnerapi.JobSpec {
	e.t.Helper()
	spec, err := e.svcs.CIRunner.Claim(testCtx, r, runnerapi.ClaimRequest{Protocol: protocol})
	if err != nil {
		e.t.Fatalf("claim: %v", err)
	}
	return spec
}

func (e *ciEnv) actionsBot() int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT actions_bot_user_id()`).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func wantPermissions(t *testing.T, job model.WorkflowJob, want map[string]string) {
	t.Helper()
	if !maps.Equal(job.Permissions, want) {
		t.Errorf("job %s permissions = %v, want %v", job.Name, job.Permissions, want)
	}
}

func TestPermissions_AreStoredOnEachJobAndAgainOnARerun(t *testing.T) {
	e := newCIEnv(t, nil)
	sha := e.commit(e.repo, "main", map[string]string{ciPath: permissionsWorkflow, ".cloudzilla/workflows/plain.yml": ciWorkflow})
	e.pushBranch("main", sha, e.owner.id)
	for _, run := range e.runs() {
		if run.WorkflowPath != ciPath {
			wantPermissions(t, e.job(run, "test"), map[string]string{"contents": "read", "packages": "read"})
			continue
		}
		for range 2 {
			wantPermissions(t, e.job(run, "some"), map[string]string{"issues": "write"})
			if p := e.job(run, "all").Permissions; len(p) != 6 || p["contents"] != "write" {
				t.Errorf("write-all = %v", p)
			}
			if run.Attempt == 1 {
				if err := e.svcs.WorkflowRun.Cancel(testCtx, e.repo, run.Number, e.owner.id); err != nil {
					t.Fatal(err)
				}
				if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false); err != nil {
					t.Fatal(err)
				}
				run = e.run(run.Number)
			}
		}
	}
}

func TestPermissions_AForkRunOnlyReads(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	sha := e.commit(e.fork, "fix-x", map[string]string{ciPath: permissionsWorkflow})
	e.svcs.WorkflowRun.OnPush(testCtx, e.fork, e.forker.id, []*packp.Command{{Name: plumbing.NewBranchReferenceName("fix-x"), New: sha}})
	run := e.runs()[0]
	if run.SHA != sha.String() || !run.NoSecrets {
		t.Fatalf("run = %+v", run)
	}
	wantPermissions(t, e.job(run, "some"), map[string]string{"issues": "read"})
	for name, level := range e.job(run, "all").Permissions {
		if level != "read" {
			t.Errorf("a fork Run has %s: %s", name, level)
		}
	}
}

func TestRerun_AWorkflowTokenCannotStartAForkRun(t *testing.T) {
	e := newForkCIEnv(t)
	run := e.waitForRuns(1)[0]
	bot := e.actionsBot()
	jobs, err := e.svcs.WorkflowRun.ListJobs(testCtx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobgrant.With(testCtx, jobgrant.Grant{RepoID: e.repo.ID, JobID: jobs[0].ID, BotID: bot, RepoReadable: true, Permissions: jobgrant.All(jobgrant.Write)}, jobgrant.AccessWrite)
	if err := e.svcs.WorkflowRun.Cancel(ctx, e.repo, run.Number, bot); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Rerun(ctx, e.repo, run.Number, bot, false); !errors.Is(err, service.ErrWorkflowForbidden) {
		t.Errorf("err = %v", err)
	}
	if got := e.run(run.Number); got.Status != model.CIStatusCancelled || got.Attempt != 1 {
		t.Errorf("run = %s, attempt %d", got.Status, got.Attempt)
	}
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false); err != nil {
		t.Errorf("the owner: %v", err)
	}
}

func TestRunnerProtocol_AnOldRunnerLeavesNewJobsAlone(t *testing.T) {
	const plain = "on: push\njobs:\n  a:\n    runs-on: linux\n    steps:\n      - run: x\n"
	for name, tt := range map[string]struct {
		workflow string
		stored   bool
		old      bool
	}{
		"an environment":               {plain + "    environment: production\n", false, true},
		"nothing new":                  {plain, false, true},
		"permissions":                  {"permissions: {}\n" + plain, false, false},
		"services":                     {plain + "    services: {db: {image: x}}\n", false, false},
		"cache":                        {plain + "    cache: [{key: k, path: p}]\n", false, false},
		"a step id":                    {plain + "        id: x\n", false, false},
		"outputs":                      {plain + "    outputs: {x: y}\n", false, false},
		"github.token":                 {plain + "        env: {T: '${{ github.token }}'}\n", false, false},
		"secrets.GITHUB_TOKEN":         {plain + "        env: {T: '${{ secrets.GITHUB_TOKEN }}'}\n", false, false},
		"github.server_url":            {plain + "        env: {T: '${{ github.server_url }}'}\n", false, false},
		"an inherited server_url":      {"env: {T: '${{ github.server_url }}'}\n" + plain, false, false},
		"a directory":                  {plain + "        working-directory: a\n", false, true},
		"a directory's expression":     {plain + "        working-directory: ${{ github.sha }}\n", false, false},
		"a stored GITHUB_TOKEN secret": {plain + "        env: {T: '${{ secrets.GITHUB_TOKEN }}'}\n", true, true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCIEnv(t, nil)
			if tt.stored {
				testutil.Exec(t, e.db, `INSERT INTO ci_secrets (repo_id, name, value_enc) VALUES ($1, 'GITHUB_TOKEN', '')`, e.repo.ID)
			}
			if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, "production"); err != nil {
				t.Fatal(err)
			}
			sha := e.commit(e.repo, "main", map[string]string{ciPath: tt.workflow})
			e.pushBranch("main", sha, e.owner.id)
			r := e.runner()
			if spec := e.claim(r, 0); (spec != nil) != tt.old {
				t.Fatalf("an old runner got %v", spec)
			} else if spec != nil {
				if spec.WorkflowToken != "" {
					t.Error("an old runner got a Workflow token it would not mask")
				}
				return
			}
			if spec := e.claim(r, runnerapi.Protocol); spec == nil || spec.WorkflowToken == "" || spec.GitHub["server_url"] != "http://cz.test" {
				t.Errorf("a new runner got %+v", spec)
			}
			if got, err := e.svcs.CIRunner.GetRunner(testCtx, r.ID); err != nil || got.Protocol != runnerapi.Protocol {
				t.Errorf("recorded protocol = %+v, %v", got, err)
			}
		})
	}
}

func TestRunnerProtocol_AURLNeedsVersionTwo(t *testing.T) {
	e := newCIEnv(t, nil)
	if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, "production"); err != nil {
		t.Fatal(err)
	}
	e.pushWorkflow("on: push\njobs:\n  a:\n    runs-on: linux\n    environment: {name: production, url: 'https://x.test'}\n    steps:\n      - run: x\n")
	r := e.runner()
	if spec := e.claim(r, 1); spec != nil {
		t.Errorf("a protocol 1 runner got %+v", spec)
	}
	if spec := e.claim(r, 2); spec == nil || spec.EnvironmentURL != "https://x.test" {
		t.Errorf("a protocol 2 runner got %+v", spec)
	}
}

func TestWorkflowToken_LivesAsLongAsItsJob(t *testing.T) {
	for name, end := range map[string]func(e *ciEnv, r *model.CIRunner, spec *runnerapi.JobSpec) error{
		"finish": func(e *ciEnv, r *model.CIRunner, spec *runnerapi.JobSpec) error {
			return e.svcs.CIRunner.Finish(testCtx, r, spec.JobID, runnerapi.FinishRequest{Result: "success"})
		},
		"cancel": func(e *ciEnv, _ *model.CIRunner, spec *runnerapi.JobSpec) error {
			return e.svcs.WorkflowRun.Cancel(testCtx, e.repo, spec.RunNumber, e.owner.id)
		},
		"runner lost": func(e *ciEnv, _ *model.CIRunner, spec *runnerapi.JobSpec) error {
			testutil.Exec(e.t, e.db, `UPDATE workflow_jobs SET lease_until = NOW() - interval '1 minute' WHERE id = $1`, spec.JobID)
			_, err := e.svcs.WorkflowRun.SweepLostJobs(testCtx, time.Now())
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCIEnv(t, nil)
			sha := e.commit(e.repo, "main", map[string]string{ciPath: permissionsWorkflow})
			e.pushBranch("main", sha, e.owner.id)
			r := e.runner()
			spec := e.claim(r, runnerapi.Protocol)
			g, err := e.svcs.CIRunner.VerifyWorkflowToken(testCtx, spec.WorkflowToken)
			if err != nil || g == nil || g.JobID != spec.JobID || g.RepoID != e.repo.ID || !g.Permissions.CanWrite("contents") {
				t.Fatalf("grant = %+v, %v", g, err)
			}
			if err := end(e, r, spec); err != nil {
				t.Fatal(err)
			}
			if g, err := e.svcs.CIRunner.VerifyWorkflowToken(testCtx, spec.WorkflowToken); err != nil || g != nil {
				t.Errorf("the token still works: %+v, %v", g, err)
			}
		})
	}
}

func TestWorkflowToken_ItsPushesAndPullRequestsStartNoRuns(t *testing.T) {
	e := newCIEnv(t, nil)
	bot := e.actionsBot()
	sha := e.commit(e.repo, "main", map[string]string{ciPath: permissionsWorkflow})
	e.commit(e.repo, "topic", map[string]string{ciPath: permissionsWorkflow, "a.txt": "a"})

	e.pushBranch("main", sha, bot)
	pr := &model.PullRequest{ID: 0, RepoID: e.repo.ID, Number: 1, HeadBranch: "topic", BaseBranch: "main"}
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil, pr, "opened", bot)
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil, pr, "reopened", bot)
	if runs := e.runs(); len(runs) != 0 {
		t.Fatalf("the bot started %d runs", len(runs))
	}
	e.pushBranch("main", sha, e.owner.id)
	if runs := e.runs(); len(runs) != 1 {
		t.Errorf("a person's push started %d runs, want 1", len(runs))
	}
}
