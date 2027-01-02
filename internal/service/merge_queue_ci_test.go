package service_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const queuePath = ".cloudzilla/workflows/queue.yml"

func (e *ciEnv) requireQueue() {
	e.t.Helper()
	e.exec(`INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, 'main', '{ci/test}', TRUE)`, e.repo.ID)
}

func (e *ciEnv) passed(sha string) {
	e.t.Helper()
	e.exec(`INSERT INTO commit_statuses (repo_id, sha, context, state, creator_id) VALUES ($1, $2, 'ci/test', 'success', $3)
		ON CONFLICT (repo_id, sha, context) DO UPDATE SET state = 'success'`, e.repo.ID, sha, e.owner.id)
}

func (e *ciEnv) enqueue(pr *model.PullRequest) *model.MergeQueueEntry {
	e.t.Helper()
	fresh, err := e.svcs.Pull.GetByID(testCtx, pr.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svcs.MergeQueue.Add(testCtx, e.repo, fresh, service.QueueAsk{
		Strategy: "squash", Actor: service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, Publish: service.PublishAnswer(true),
		Seen: service.SeenHeads{Head: fresh.HeadSHA}, Approves: []string{fresh.HeadSHA},
	}); err != nil {
		e.t.Fatalf("add #%d: %v", pr.Number, err)
	}
	testutil.WaitForBackground(e.t)
	return e.entryOf(pr)
}

func (e *ciEnv) entryOf(pr *model.PullRequest) *model.MergeQueueEntry {
	e.t.Helper()
	entry, _, err := store.NewMergeQueueStore(e.db).EntryOf(testCtx, pr.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return entry
}

func (e *ciEnv) ownPull(branch string) *model.PullRequest {
	e.t.Helper()
	if err := e.svcs.Code.CreateBranch(testCtx, service.FullView(e.repo), branch, "main"); err != nil {
		e.t.Fatal(err)
	}
	e.passed(e.commit(e.repo, branch, map[string]string{branch + ".txt": branch}).String())
	return e.openPull(branch)
}

func (e *ciEnv) queueRunOf(pr *model.PullRequest) *model.WorkflowRun {
	e.t.Helper()
	for _, r := range e.runs() {
		if r.Event == model.RunEventQueue && r.PullRequestID != nil && *r.PullRequestID == pr.ID {
			return &r
		}
	}
	return nil
}

func TestMergeQueue_ItsRunDecides(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	one, two := e.ownPull("one"), e.ownPull("two")
	e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
	e.requireQueue()
	e.enqueue(one)
	second := e.enqueue(two)
	run, behind := e.queueRunOf(one), e.queueRunOf(two)
	if run == nil || behind == nil || run.NoSecrets || behind.SHA != second.CommitSHA {
		t.Fatalf("runs = %+v, %+v", run, behind)
	}

	e.finish(*run, "test", model.CIStatusFailure)
	testutil.WaitForBackground(t)
	if e.entryOf(one) != nil {
		t.Error("the failed one is still queued")
	}
	if got := e.run(behind.Number).Status; got != model.CIStatusCancelled {
		t.Errorf("the Run on top of the failed one = %s", got)
	}
	again := e.queueRunOf(two)
	if again == nil || again.ID == behind.ID {
		t.Fatal("the second isn't tested again")
	}
	e.finish(*again, "test", model.CIStatusSuccess)
	testutil.WaitForBackground(t)
	if pr, err := e.svcs.Pull.GetByID(testCtx, two.ID); err != nil || pr.State != model.PRStateMerged || pr.MergedCommitSHA != again.SHA {
		t.Errorf("the second = %+v, %v; want it merged as %s", pr, err, again.SHA)
	}
}

func TestMergeQueue_StartsNoRunForTheSameFiles(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
	e.requireQueue()
	pr := e.ownPull("one")
	e.enqueue(pr)
	if got := e.queueRunOf(pr); got != nil {
		t.Errorf("run = %+v", got)
	}
	if got, err := e.svcs.Pull.GetByID(testCtx, pr.ID); err != nil || got.State != model.PRStateMerged {
		t.Errorf("pull request = %+v, %v", got, err)
	}
}

func TestMergeQueue_AForksEntryHasNoSecretsAndNobodyBesideIt(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
	e.requireQueue()
	e.passed(e.forkSHA.String())
	own := e.ownPull("own")
	other := e.commit(e.repo, "main", map[string]string{"later.txt": "later"}).String()

	for name, ask := range map[string]service.QueueAsk{
		"a token's":                    {Seen: service.SeenHeads{Head: e.forkSHA.String()}},
		"one that names no commit":     {},
		"one that names another":       {Approves: []string{other}},
		"one that saw an older commit": {Seen: service.SeenHeads{Head: strings.Repeat("1", 40)}, Approves: []string{strings.Repeat("1", 40)}},
	} {
		ask.Strategy, ask.Actor, ask.Publish = "squash", service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, service.PublishAnswer(true)
		if _, err := e.svcs.MergeQueue.Add(testCtx, e.repo, e.pull, ask); err == nil {
			t.Fatalf("%s request approved the fork's Run", name)
		}
	}
	for seen, want := range map[string]string{"": e.forkSHA.String(), other: other} {
		if heads, err := e.svcs.MergeQueue.ApprovesRuns(testCtx, e.repo, "main", []model.PullRequest{*e.pull}, service.SeenHeads{Head: seen}); err != nil || !slices.Equal(heads, []string{want}) {
			t.Errorf("for a page that shows %q the dialog speaks of %q, %v; want %s", seen, heads, err, want)
		}
	}
	e.enqueue(e.pull)
	if run := e.queueRunOf(e.pull); run == nil || !run.NoSecrets || run.Status != model.CIStatusQueued {
		t.Fatalf("the fork's run = %+v", run)
	}
	if behind := e.enqueue(own); behind.State != model.MergeQueueWaiting || behind.Note != "fork 1" || e.queueRunOf(own) != nil {
		t.Errorf("the own one behind it = %+v", behind)
	}
	e.finish(*e.queueRunOf(e.pull), "test", model.CIStatusSuccess)
	testutil.WaitForBackground(t)
	if run := e.queueRunOf(own); run == nil || run.NoSecrets {
		t.Errorf("once the fork's has landed = %+v", run)
	}
}

func TestMergeQueue_AutoMergeDoesNotApproveAForksRun(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
	e.requireQueue()
	e.passed(e.forkSHA.String())
	if err := e.svcs.Pull.EnableAutoMerge(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, e.owner.id, "squash", nil, e.forkSHA.String()); err != nil {
		t.Fatal(err)
	}
	e.svcs.Merge.AutoAfter(e.repo.OwnerName, e.repo.Name, e.pull.ID)
	if e.entryOf(e.pull) != nil || e.queueRunOf(e.pull) != nil {
		t.Fatal("it joined without an approval")
	}
	// Such a Run has ended without anybody having read the commit.
	e.exec(`UPDATE workflow_runs SET status = 'failure', started_at = NOW() WHERE repo_id = $1`, e.repo.ID)
	e.svcs.Merge.AutoAfter(e.repo.OwnerName, e.repo.Name, e.pull.ID)
	if e.entryOf(e.pull) != nil {
		t.Fatal("it joined after a Run that failed before an approval")
	}
	e.exec(`UPDATE workflow_runs SET status = 'waiting', started_at = NULL WHERE repo_id = $1`, e.repo.ID)

	if err := e.svcs.WorkflowRun.Approve(testCtx, e.repo, 1, e.owner.id); err != nil {
		t.Fatal(err)
	}
	if j, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil); err != nil || j == nil {
		t.Fatalf("claim: %v, %v", j, err)
	}
	e.finish(e.run(1), "test", model.CIStatusSuccess)
	testutil.WaitForBackground(t)
	if e.queueRunOf(e.pull) == nil {
		t.Error("it didn't join after the approval")
	}
}

func TestMergeQueue_AHeadThatIsNoBranchCountsAsAForks(t *testing.T) {
	for name, head := range map[string]func(e *forkCIEnv) string{
		"a pull request's ref": func(*forkCIEnv) string { return "refs/pull/1/head" },
		"a commit":             func(e *forkCIEnv) string { return e.forkSHA.String() },
	} {
		t.Run(name, func(t *testing.T) {
			e := newForkCIEnv(t)
			e.waitForRuns(1)
			e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
			e.requireQueue()
			e.passed(e.forkSHA.String())
			pr := e.oldPull(e.repo, e.forker, head(e), e.forkSHA)
			if _, err := e.svcs.MergeQueue.Add(testCtx, e.repo, pr, service.QueueAsk{
				Strategy: "squash", Actor: service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, Publish: service.PublishAnswer(true),
			}); err == nil {
				t.Fatal("it joined without an approval")
			}
			e.enqueue(pr)
			if run := e.queueRunOf(pr); run == nil || !run.NoSecrets {
				t.Errorf("run = %+v, want one without secrets", run)
			}
		})
	}
}

const twoJobsWorkflow = "on: [merge_group, pull_request]\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make test\n  lint:\n    runs-on: linux\n    steps:\n      - run: make lint\n"

func TestMergeQueue_LandingLetsOptionalJobsFinish(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	pr := e.ownPull("one")
	e.commit(e.repo, "main", map[string]string{queuePath: twoJobsWorkflow})
	e.requireQueue()
	e.enqueue(pr)
	run := e.queueRunOf(pr)
	e.finish(*run, "test", model.CIStatusSuccess)
	e.svcs.MergeQueue.Wake(e.repo.ID)
	testutil.WaitForBackground(t)
	if got, err := e.svcs.Pull.GetByID(testCtx, pr.ID); err != nil || got.State != model.PRStateMerged {
		t.Fatalf("pull request = %+v, %v", got, err)
	}
	if got := e.run(run.Number).Status; got.Finished() {
		t.Fatalf("its open Run = %s", got)
	}
	e.finish(*run, "lint", model.CIStatusSuccess)
	if s, _ := e.status(run.SHA, "ci/lint"); s.State != model.CommitStatusSuccess {
		t.Errorf("ci/lint on main = %+v", s)
	}
}

func TestMergeQueue_AForkNeedsNoApprovalWhereNothingRuns(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	e.requireQueue()
	e.passed(e.forkSHA.String())
	e.commit(e.repo, "main", map[string]string{"later.txt": "later"})
	add := func() error {
		_, err := e.svcs.MergeQueue.Add(testCtx, e.repo, e.pull, service.QueueAsk{
			Strategy: "squash", Actor: service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, Publish: service.PublishAnswer(true),
		})
		testutil.WaitForBackground(t)
		return err
	}
	if heads, err := e.svcs.MergeQueue.ApprovesRuns(testCtx, e.repo, "main", []model.PullRequest{*e.pull}, service.SeenHeads{}); err != nil || len(heads) != 0 {
		t.Errorf("the dialog would speak of %q, %v", heads, err)
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	if e.entryOf(e.pull) == nil || e.queueRunOf(e.pull) != nil {
		t.Fatalf("entry = %+v, run = %+v", e.entryOf(e.pull), e.queueRunOf(e.pull))
	}

	e.commit(e.repo, "main", map[string]string{queuePath: queueWorkflow})
	e.svcs.MergeQueue.Wake(e.repo.ID)
	testutil.WaitForBackground(t)
	if e.entryOf(e.pull) != nil || e.queueRunOf(e.pull) != nil {
		t.Error("a Workflow that came later ran the fork's code without an approval")
	}
	if err := add(); err == nil {
		t.Error("it joined again without one")
	}
}

func TestMergeQueue_AForksOwnQueueWorkflowNeedsAnApproval(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	e.requireQueue()
	head := e.commit(e.fork, "fix-x", map[string]string{queuePath: queueWorkflow})
	if err := e.svcs.Pull.FollowForkHead(testCtx, e.pull, e.fork, e.forker.id, service.RefUpdate{}); err != nil {
		t.Fatal(err)
	}
	e.passed(head.String())
	if _, err := e.svcs.MergeQueue.Add(testCtx, e.repo, e.pull, service.QueueAsk{
		Strategy: "squash", Actor: service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, Publish: service.PublishAnswer(true),
	}); err == nil || !strings.Contains(err.Error(), "approve a Run") {
		t.Errorf("err = %v", err)
	}
}

func TestAutoMerge_AnOptionalJobsFailureDoesNotStopIt(t *testing.T) {
	for _, required := range []bool{true, false} {
		e := newCIEnv(t, nil)
		e.commit(e.repo, "main", map[string]string{ciPath: twoJobsWorkflow})
		if required {
			e.exec(`INSERT INTO branch_protections (repo_id, pattern, require_status_checks) VALUES ($1, 'main', '{ci/test}')`, e.repo.ID)
		}
		if err := e.svcs.Code.CreateBranch(testCtx, service.FullView(e.repo), "one", "main"); err != nil {
			t.Fatal(err)
		}
		sha := e.commit(e.repo, "one", map[string]string{"one.txt": "one"})
		pr := e.openPull("one")
		pr.HeadSHA = sha.String()
		e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, e.repo, pr, "opened", e.owner.id)
		if err := e.svcs.Pull.EnableAutoMerge(testCtx, e.repo.OwnerName, e.repo.Name, pr.Number, e.owner.id, "squash", nil, ""); err != nil {
			t.Fatal(err)
		}
		run := e.onlyRun()
		e.finish(run, "test", model.CIStatusSuccess)
		e.finish(run, "lint", model.CIStatusFailure)
		testutil.WaitForBackground(t)
		got, err := e.svcs.Pull.GetByID(testCtx, pr.ID)
		if err != nil {
			t.Fatal(err)
		}
		if merged := got.State == model.PRStateMerged; merged != required {
			t.Errorf("with required checks %t: merged = %t", required, merged)
		}
	}
}

func TestAutoMerge_AnAdministratorsNeverGoesPastARule(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: twoJobsWorkflow})
	e.exec(`INSERT INTO branch_protections (repo_id, pattern, require_status_checks, allow_admin_bypass) VALUES ($1, 'main', '{ci/test}', TRUE)`, e.repo.ID)
	if err := e.svcs.Code.CreateBranch(testCtx, service.FullView(e.repo), "one", "main"); err != nil {
		t.Fatal(err)
	}
	sha := e.commit(e.repo, "one", map[string]string{"one.txt": "one"})
	pr := e.openPull("one")
	pr.HeadSHA = sha.String()
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, e.repo, pr, "opened", e.owner.id)
	if err := e.svcs.Pull.EnableAutoMerge(testCtx, e.repo.OwnerName, e.repo.Name, pr.Number, e.owner.id, "squash", nil, ""); err != nil {
		t.Fatal(err)
	}
	e.svcs.Merge.AutoAfter(e.repo.OwnerName, e.repo.Name, pr.ID)
	run := e.onlyRun()
	e.finish(run, "lint", model.CIStatusSuccess)
	e.finish(run, "test", model.CIStatusFailure)
	testutil.WaitForBackground(t)
	if got, err := e.svcs.Pull.GetByID(testCtx, pr.ID); err != nil || got.State != model.PRStateOpen {
		t.Errorf("pull request = %+v, %v; want it open", got, err)
	}
}

func TestMergeQueue_NoRunHoldsAForksCodeThatNobodyApproved(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	e.requireQueue()
	e.passed(e.forkSHA.String())
	if err := e.svcs.Code.CreateBranch(testCtx, service.FullView(e.fork), "runs", "main"); err != nil {
		t.Fatal(err)
	}
	e.passed(e.commit(e.fork, "runs", map[string]string{queuePath: queueWorkflow}).String())
	approved, err := e.svcs.Pull.CreateFromHead(testCtx, e.repo.OwnerName, e.repo.Name, e.fork.OwnerName+"/"+e.fork.Name, e.forker.id, "Runs", "", "runs", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.waitForRuns(1)
	e.commit(e.repo, "main", map[string]string{"later.txt": "later"})
	if _, err := e.svcs.MergeQueue.Add(testCtx, e.repo, e.pull, service.QueueAsk{
		Strategy: "squash", Actor: service.CloseActor{UserID: e.owner.id, Username: e.owner.name}, Publish: service.PublishAnswer(true),
	}); err != nil {
		t.Fatal(err)
	}
	testutil.WaitForBackground(t)
	if behind := e.enqueue(approved); behind.State != model.MergeQueueWaiting || behind.Note != "fork 1" || e.queueRunOf(approved) != nil {
		t.Errorf("the approved one = %+v, its Run = %+v", behind, e.queueRunOf(approved))
	}
}
