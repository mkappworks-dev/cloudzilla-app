package service_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const queueWorkflow = "on: merge_group\npermissions: write-all\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make test\n"

func (e *ciEnv) queueCommit(pr *model.PullRequest, content string, untrusted bool) model.WorkflowRun {
	e.t.Helper()
	sha := e.commit(e.repo, "queued", map[string]string{ciPath: content + "# " + strconv.Itoa(len(e.runs())) + "\n"})
	if err := e.svcs.WorkflowRun.OnQueueCommit(testCtx, e.repo, pr, sha.String(), e.owner.id, untrusted); err != nil {
		e.t.Fatal(err)
	}
	return e.runs()[0]
}

func (e *ciEnv) openPull(head string) *model.PullRequest {
	e.t.Helper()
	pr := &model.PullRequest{RepoID: e.repo.ID, AuthorID: e.owner.id, Title: "t", State: model.PRStateOpen, HeadBranch: head, BaseBranch: "main"}
	if err := store.NewPullStore(e.db).Create(testCtx, pr); err != nil {
		e.t.Fatal(err)
	}
	return pr
}

func TestQueueRun_ReplacesTheOneOfTheOlderCommit(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	pr := e.openPull("feature")
	other := e.queueCommit(e.openPull("other"), queueWorkflow, false)
	first := e.queueCommit(pr, queueWorkflow, false)
	if first.Event != "merge_group" || first.Ref != service.QueueRef(pr.Number).String() || first.NoSecrets || first.Status != model.CIStatusQueued ||
		first.PullRequestID == nil || *first.PullRequestID != pr.ID || first.TriggerUserID == nil || *first.TriggerUserID != e.owner.id {
		t.Fatalf("run = %+v", first)
	}
	if j, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil); err != nil || j == nil {
		t.Fatalf("claim: %v, %v", j, err)
	}

	second := e.queueCommit(pr, queueWorkflow, false)

	if got := e.run(first.Number).Status; got != model.CIStatusCancelled {
		t.Errorf("the older commit's Run = %s", got)
	}
	if got := e.run(second.Number).Status; got != model.CIStatusQueued {
		t.Errorf("the new commit's Run = %s", got)
	}
	if got := e.run(other.Number).Status; got == model.CIStatusCancelled {
		t.Error("another pull request's Run was cancelled")
	}
	if err := e.svcs.WorkflowRun.CancelQueueRuns(testCtx, e.repo, pr.Number); err != nil {
		t.Fatal(err)
	}
	if got := e.run(second.Number).Status; got != model.CIStatusCancelled {
		t.Errorf("after the entry left = %s", got)
	}
}

func TestQueueRun_IsNotCancelledByTheQueueLimit(t *testing.T) {
	e := newCIEnv(t, func(c *config.CIConfig) { c.MaxQueuedRunsPerRepo = 1 })
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	queued := e.queueCommit(e.openPull("feature"), queueWorkflow, false)
	push := strings.Replace(queueWorkflow, "merge_group", "push", 1)
	for _, b := range []string{"b1", "b2"} {
		e.pushBranch(b, e.commit(e.repo, b, map[string]string{ciPath: push}), e.owner.id)
	}
	if got := e.run(queued.Number).Status; got != model.CIStatusQueued {
		t.Errorf("the queue's Run = %s", got)
	}
	if got := e.run(queued.Number + 1).Status; got != model.CIStatusCancelled {
		t.Errorf("the oldest other Run = %s", got)
	}
}

func TestQueueRun_OfAForkGetsNoSecretAndClonesTheBase(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	run := e.queueCommit(e.pull, queueWorkflow, true)
	if !run.NoSecrets || run.Status != model.CIStatusQueued {
		t.Fatalf("run = %+v, want a queued one without secrets", run)
	}
	for name, level := range e.job(run, "test").Permissions {
		if level != "read" {
			t.Errorf("its token has %s: %s", name, level)
		}
	}
	reg, err := e.svcs.CIRunner.CreateRegistrationToken(testCtx, nil, e.owner.id)
	if err != nil {
		t.Fatal(err)
	}
	runner, _, err := e.svcs.CIRunner.Register(testCtx, reg, "r1", []string{"linux"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := e.svcs.CIRunner.Claim(testCtx, runner, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol})
	if err != nil || spec == nil {
		t.Fatalf("claim: %v %v", spec, err)
	}
	if want := "http://cz.test/" + e.repo.OwnerName + "/" + e.repo.Name + ".git"; spec.CloneURL != want {
		t.Errorf("clone url = %q, want the base's %q", spec.CloneURL, want)
	}
	if tok, err := e.svcs.CIRunner.VerifyJobToken(testCtx, spec.Token); err != nil || tok.CloneRepoID != e.repo.ID || !tok.NoSecrets {
		t.Errorf("token = %+v, %v", tok, err)
	}
}

func TestQueueRun_ReadsCachesAndSavesNone(t *testing.T) {
	e := newCacheEnv(t, nil)
	pr := e.pull("feature", "release")
	e.save(e.push("main"), "main", "m")
	e.save(e.push("release"), "release", "r")
	e.save(e.tokenFor("pull_request", "refs/pull/1/head", &pr.ID), "pull", "p")
	tok := e.tokenFor("merge_group", "refs/queue/1", &pr.ID)
	for key, want := range map[string]string{"main": "m", "release": "r", "pull": ""} {
		if got := e.restore(tok, cacheV1, key); got != want {
			t.Errorf("restores %s = %q, want %q", key, got, want)
		}
	}
	for _, namespace := range []string{"", "other"} {
		tok.CacheNamespace = namespace
		if _, _, err := e.svcs.CICache.Save(testCtx, tok, "new", cacheV1, -1, strings.NewReader("x")); !errors.Is(err, service.ErrCacheReadOnly) {
			t.Errorf("namespace %q: save = %v", namespace, err)
		}
	}
}

func TestQueueRun_IsNeitherABranchNorATag(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", model.CIEnvironmentRules{RestrictRefs: true, BranchPatterns: []string{"**"}, TagPatterns: []string{"**"}})
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	run := e.queueCommit(e.openPull("feature"), strings.Replace(deployWorkflow, "push", "merge_group", 1), false)
	if run.Event != "merge_group" || plumbing.ReferenceName(run.Ref).IsBranch() {
		t.Fatalf("run = %+v", run)
	}
	e.finish(run, "build", model.CIStatusSuccess)
	e.want(run, model.CIStatusFailure, "deploy", model.CIStatusFailure, "a merge queue may not deploy to production")
}
