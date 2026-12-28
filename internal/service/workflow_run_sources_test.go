package service_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func actionThatRuns(cmd string) string {
	return "runs:\n  using: composite\n  steps:\n    - {run: " + cmd + ", shell: sh}\n"
}

func (e *ciEnv) waitRun(number int, what string, ok func(model.WorkflowRun) bool) model.WorkflowRun {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		run, err := e.svcs.WorkflowRun.GetRun(testCtx, service.FullView(e.repo), number)
		if err == nil && ok(*run) {
			return *run
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("run %d is not %s: %+v %v", number, what, run, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func settled(r model.WorkflowRun) bool { return r.FetchingSince == nil }

// The commands of every Step, in order.
func (e *ciEnv) commands(run model.WorkflowRun) string {
	e.t.Helper()
	jobs, err := e.svcs.WorkflowRun.ListJobs(testCtx, run.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, j := range jobs {
		steps, err := e.svcs.WorkflowRun.ListSteps(testCtx, j.ID)
		if err != nil {
			e.t.Fatal(err)
		}
		for _, s := range steps {
			out = append(out, s.Run)
		}
	}
	return strings.Join(out, ",")
}

func (e *ciEnv) statusOf(sha, context string) string {
	e.t.Helper()
	var state string
	_ = e.db.QueryRow(`SELECT state FROM commit_statuses WHERE repo_id = $1 AND sha = $2 AND context = $3`, e.repo.ID, sha, context).Scan(&state)
	return state
}

func TestRunSources_AllThreeKindsRunAndARerunKeepsTheirCommits(t *testing.T) {
	o := newOutsideEnv(t, nil)
	sibling := o.ownedRepo(o.owner)
	first := o.commit(sibling, "main", map[string]string{"action.yml": actionThatRuns("sibling-1")})
	o.setRef(sibling, "refs/tags/v1", first)
	deep := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"deep/action.yml": actionThatRuns("outside")})
	top := o.publish("refs/heads/top", deep, map[string]string{"action.yml": strings.ReplaceAll("runs:\n  using: composite\n  steps:\n    - {uses: acme/tools/deep@SHA}\n", "SHA", deep.String())})
	wf := usesWorkflow("./.cloudzilla/actions/local", sibling.OwnerName+"/"+sibling.Name+"@v1", "https://"+o.host+"/acme/tools@"+top.String())
	tip := o.commit(o.repo, "main", map[string]string{".cloudzilla/actions/local/action.yml": actionThatRuns("local"), ciPath: wf})
	o.pushBranch("main", tip, o.owner.id)

	run := o.waitRun(1, "settled", settled)
	const want = "local,sibling-1,outside"
	if got := o.commands(run); got != want || run.Status != model.CIStatusQueued {
		t.Fatalf("commands %q, status %s %s", got, run.Status, run.Error)
	}
	r := o.runner()
	if spec := o.claim(r, 2); spec != nil {
		t.Error("an older runner claimed a job with actions")
	}
	spec := o.claim(r, runnerapi.Protocol)
	if len(spec.Frames) != 4 || len(spec.Actions) != 3 || spec.Frames[0].Action != 0 || spec.Frames[1].Action != 1 || spec.Frames[3].Parent != 3 || spec.Steps[2].Frame != 4 {
		t.Errorf("frames %+v, actions %q, steps %+v", spec.Frames, spec.Actions, spec.Steps)
	}
	if err := o.svcs.WorkflowRun.FinishJob(testCtx, spec.JobID, model.CIStatusFailure, ""); err != nil {
		t.Fatal(err)
	}

	o.setRef(sibling, "refs/tags/v1", o.commit(sibling, "main", map[string]string{"action.yml": actionThatRuns("sibling-2")}))
	before := o.requests.Load()
	if err := o.svcs.WorkflowRun.Rerun(testCtx, o.repo, 1, o.owner.id, false); err != nil {
		t.Fatal(err)
	}
	run = o.waitRun(1, "settled", settled)
	if got := o.commands(run); got != want || o.requests.Load() != before {
		t.Errorf("the re-run has %q after %d requests", got, o.requests.Load()-before)
	}
}

func TestRunSources_WithdrawnAccess(t *testing.T) {
	e := newCIEnv(t, nil)
	e.setPrivate(e.repo, true)
	sibling := e.ownedRepo(e.owner)
	e.setPrivate(sibling, true)
	share := func(on bool) { e.exec(`UPDATE repositories SET share_ci_sources = $2 WHERE id = $1`, sibling.ID, on) }
	share(true)
	e.commit(sibling, "main", map[string]string{"action.yml": echoAction})
	wf := usesWorkflow(sibling.OwnerName+"/"+sibling.Name+"@main") + "  after:\n    runs-on: linux\n    needs: test\n    if: always()\n    steps:\n      - run: ok\n"
	tip := e.commit(e.repo, "main", map[string]string{ciPath: wf})
	r := e.runner()

	e.pushBranch("main", tip, e.owner.id)
	share(false)
	if spec := e.claim(r, runnerapi.Protocol); spec == nil || spec.Name != "after" {
		t.Errorf("claimed %+v, want the job without an action", spec)
	}
	jobs, _ := e.svcs.WorkflowRun.ListJobs(testCtx, e.onlyRun().ID)
	if jobs[0].Status != model.CIStatusFailure || !strings.Contains(jobs[0].Message, "that this one may use") {
		t.Errorf("job = %s %q", jobs[0].Status, jobs[0].Message)
	}
	if err := e.svcs.WorkflowRun.FinishJob(testCtx, jobs[1].ID, model.CIStatusSuccess, ""); err != nil {
		t.Fatal(err)
	}
	var said *service.SourceError
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, 1, e.owner.id, false); !errors.As(err, &said) {
		t.Errorf("rerun = %v", err)
	}

	share(true)
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, 1, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	spec := e.claim(r, runnerapi.Protocol)
	tok, err := e.svcs.CIRunner.VerifyJobToken(testCtx, spec.Token)
	if err != nil {
		t.Fatal(err)
	}
	body, err := e.svcs.CIRunner.ActionArchive(testCtx, tok, 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = body.Close()
	share(false)
	if _, err := e.svcs.CIRunner.ActionArchive(testCtx, tok, 1); !errors.As(err, &said) {
		t.Errorf("download = %v", err)
	}
}

func TestRunSources_ASlowHostHoldsNothingUp(t *testing.T) {
	o := newOutsideEnv(t, nil)
	block := make(chan struct{})
	o.answer = func(w http.ResponseWriter, r *http.Request) { <-block; http.Error(w, "gone", http.StatusNotFound) }
	uses := "https://" + o.host + "/acme/tools@" + strings.Repeat("a", 40)
	tip := o.commit(o.repo, "main", map[string]string{".cloudzilla/workflows/a.yml": usesWorkflow(uses), ".cloudzilla/workflows/b.yml": ciWorkflow})
	start := time.Now()
	o.pushBranch("main", tip, o.owner.id)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the push took %s", d)
	}
	r := o.runner()
	if spec := o.claim(r, runnerapi.Protocol); spec == nil || spec.RunNumber != 2 {
		t.Errorf("the other run did not start: %+v", spec)
	}
	if run := o.waitRun(1, "fetching", func(r model.WorkflowRun) bool { return r.FetchingSince != nil }); run.Status != model.CIStatusQueued {
		t.Errorf("status %s", run.Status)
	}
	close(block)
	run := o.waitRun(1, "settled", settled)
	if run.Status != model.CIStatusFailure || !strings.Contains(run.Error, "was not found, or it is not public") || o.statusOf(run.SHA, "ci/a") != "failure" {
		t.Errorf("%s %q %q", run.Status, run.Error, o.statusOf(run.SHA, "ci/a"))
	}

	o.answer = nil
	sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction})
	o.exec(`UPDATE workflow_runs SET workflow_content = $2 WHERE id = $1`, run.ID, strings.ReplaceAll(run.WorkflowContent, strings.Repeat("a", 40), sha.String()))
	if err := o.svcs.WorkflowRun.Rerun(testCtx, o.repo, 1, o.owner.id, true); err != nil {
		t.Fatal(err)
	}
	run = o.waitRun(1, "settled", settled)
	if run.Status != model.CIStatusQueued || run.Error != "" || o.commands(run) != "echo" || o.statusOf(run.SHA, "ci/a") != "success" {
		t.Errorf("after the re-run: %s %q %q", run.Status, run.Error, o.statusOf(run.SHA, "ci/a"))
	}
}

func TestRunSources_AnAbandonedFetchFails(t *testing.T) {
	o := newOutsideEnv(t, nil)
	block := make(chan struct{})
	defer close(block)
	o.answer = func(http.ResponseWriter, *http.Request) { <-block }
	o.pushBranch("main", o.commit(o.repo, "main", map[string]string{ciPath: usesWorkflow("https://" + o.host + "/a/b@" + strings.Repeat("a", 40))}), o.owner.id)
	run := o.onlyRun()
	if err := o.svcs.WorkflowRun.SweepFetches(testCtx); err != nil {
		t.Fatal(err)
	}
	if o.onlyRun().Status != model.CIStatusQueued {
		t.Error("the sweep ended a fetch that has just begun")
	}
	o.exec(`UPDATE workflow_runs SET fetching_since = NOW() - INTERVAL '6 minutes' WHERE id = $1`, run.ID)
	o.exec(`UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, o.repo.ID)
	if err := o.svcs.WorkflowRun.SweepFetches(testCtx); err != nil {
		t.Errorf("a deleted repository: %v", err)
	}
	o.exec(`UPDATE repositories SET deleted_at = NULL WHERE id = $1`, o.repo.ID)
	if err := o.svcs.WorkflowRun.SweepFetches(testCtx); err != nil {
		t.Fatal(err)
	}
	if run = o.onlyRun(); run.Status != model.CIStatusFailure || !strings.Contains(run.Error, "stopped while it fetched") {
		t.Errorf("%s %q", run.Status, run.Error)
	}
}

func TestRunSources_AForkFetchesNothingBeforeApproval(t *testing.T) {
	for name, inBase := range map[string]bool{"changed by the fork": false, "as in the base branch": true} {
		t.Run(name, func(t *testing.T) {
			o := newOutsideEnv(t, nil)
			sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction})
			wf := strings.Replace(usesWorkflow("https://"+o.host+"/acme/tools@"+sha.String()), "push", "pull_request", 1)
			o.commit(o.repo, "main", map[string]string{"a.txt": "a"})
			if inBase {
				o.commit(o.repo, "main", map[string]string{ciPath: wf})
			}
			forker := o.user()
			fork, err := o.svcs.Repo.Fork(testCtx, o.repo.OwnerName, o.repo.Name, forker.id, forker.name, service.ForkOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := o.svcs.Code.CreateBranch(testCtx, service.FullViewOf(fork.OwnerName, fork.Name), "fix", "main"); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"b.txt": "b"}
			if !inBase {
				files[ciPath] = wf
			}
			o.commit(fork, "fix", files)
			if _, err := o.svcs.Pull.CreateFromHead(testCtx, o.repo.OwnerName, o.repo.Name, fork.OwnerName+"/"+fork.Name, forker.id, "Fix", "", "fix", "main", false, nil); err != nil {
				t.Fatal(err)
			}
			run := o.waitRun(1, "settled", settled)
			sources, err := o.svcs.WorkflowRun.RunSources(testCtx, run.ID)
			if err != nil || len(sources) != 1 || sources[0].SHA != sha.String() || run.Status != model.CIStatusWaiting {
				t.Fatalf("sources %+v %v, status %s", sources, err, run.Status)
			}
			if got := o.commands(run); inBase != (got == "echo") || inBase != (o.requests.Load() > 0) {
				t.Errorf("commands %q after %d requests", got, o.requests.Load())
			}
			if err := o.svcs.WorkflowRun.Approve(testCtx, o.repo, 1, o.owner.id); err != nil {
				t.Fatal(err)
			}
			run = o.waitRun(1, "settled", settled)
			if run.Status != model.CIStatusQueued || o.commands(run) != "echo" {
				t.Errorf("approved: %s %q %q", run.Status, run.Error, o.commands(run))
			}
		})
	}
}

func TestRunSources_AResolveFailureEndsTheRun(t *testing.T) {
	e := newCIEnv(t, nil)
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: usesWorkflow("actions/checkout@v4")}), e.owner.id)
	run := e.onlyRun()
	if run.Status != model.CIStatusFailure || !strings.Contains(run.Error, "means this Instance") || e.statusOf(run.SHA, "ci/ci") != "failure" {
		t.Fatalf("%s %q", run.Status, run.Error)
	}
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, 1, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	if run = e.waitRun(1, "settled", settled); run.Status != model.CIStatusFailure || run.Attempt != 2 {
		t.Errorf("%s attempt %d", run.Status, run.Attempt)
	}
}

func TestRunSources_NothingIsLookedUpForAnotherEvent(t *testing.T) {
	e := newCIEnv(t, nil)
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: strings.Replace(usesWorkflow("actions/checkout@v4"), "push", "workflow_dispatch", 1)}), e.owner.id)
	if runs := e.runs(); len(runs) != 0 {
		t.Errorf("runs %+v", runs)
	}
	if got := e.svcs.WorkflowRun.DispatchableWorkflows(testCtx, e.repo); len(got) != 1 {
		t.Errorf("dispatchable %+v", got)
	}
}

func TestRunSources_ExpirySparesAnOpenRun(t *testing.T) {
	o := newOutsideEnv(t, nil)
	sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction})
	o.pushBranch("main", o.commit(o.repo, "main", map[string]string{ciPath: usesWorkflow("https://" + o.host + "/Acme/tools.git@" + sha.String())}), o.owner.id)
	run := o.waitRun(1, "settled", settled)
	kept := func() (n int) {
		o.exec(`UPDATE ci_action_sources SET last_used_at = NOW() - INTERVAL '100 days' WHERE sha = $1`, sha.String())
		if _, err := o.svcs.ActionSource.Sweep(testCtx, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := o.db.QueryRow(`SELECT COUNT(*) FROM ci_action_sources WHERE sha = $1`, sha.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if kept() != 1 {
		t.Error("the source of an open run expired")
	}
	if err := o.svcs.WorkflowRun.Cancel(testCtx, o.repo, run.Number, o.owner.id); err != nil {
		t.Fatal(err)
	}
	if kept() != 0 {
		t.Error("the source of a finished run was kept")
	}
}
