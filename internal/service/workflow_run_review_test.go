package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const waitingForReview = "Waiting for review: production"

func (e *gateEnv) decide(ctx context.Context, run model.WorkflowRun, userID int64, d model.DeploymentDecision) error {
	return e.svcs.WorkflowRun.ReviewDeployment(ctx, e.repo, run.Number, userID, service.DeploymentDecisionInput{
		Environment: "production", Attempt: e.run(run.Number).Attempt, Decision: d, Comment: " looks right "})
}

func (e *gateEnv) reviews(run model.WorkflowRun) []model.DeploymentReview {
	e.t.Helper()
	got, err := e.svcs.WorkflowRun.DeploymentReviews(testCtx, []int64{run.ID})
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *gateEnv) collaborator(role string) ciUser {
	e.t.Helper()
	u := e.user()
	if err := e.svcs.Repo.AddCollaborator(testCtx, e.repo, e.owner.id, u.name, role); err != nil {
		e.t.Fatal(err)
	}
	return u
}

func TestReview_AReaderWhoIsAskedApproves(t *testing.T) {
	e := newGateEnv(t)
	reviewer := e.collaborator("reader")
	e.environment("production", review, reviewer.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); !errors.Is(err, service.ErrReviewForbidden) {
		t.Errorf("an owner who is not a reviewer: %v", err)
	}
	if err := e.decide(testCtx, run, reviewer.id, model.DeploymentApproved); err != nil {
		t.Fatal(err)
	}
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	if got := e.reviews(run); len(got) != 1 || got[0].Username != reviewer.name || got[0].Decision != model.DeploymentApproved || got[0].Comment != "looks right" {
		t.Errorf("reviews = %+v", got)
	}
	if err := e.decide(testCtx, run, reviewer.id, model.DeploymentRejected); !errors.Is(err, service.ErrReviewNotWaiting) {
		t.Errorf("a second decision: %v", err)
	}
}

func TestReview_ARejectionFailsTheJob(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentRejected); err != nil {
		t.Fatal(err)
	}
	e.want(run, model.CIStatusFailure, "deploy", model.CIStatusFailure, "the deployment to production was rejected")
}

func TestReview_ApprovalDoesNotShortenTheTimer(t *testing.T) {
	e := newGateEnv(t)
	r := review
	r.WaitMinutes = 30
	e.environment("production", r, e.owner.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); err != nil {
		t.Fatal(err)
	}
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, "Waiting until 09:30 UTC")
	e.sweep(30 * time.Minute)
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
}

func TestReview_NeitherWhoReopensAPullRequestNorItsAuthorCanApprove(t *testing.T) {
	e := newGateEnv(t)
	author, matched, reopener := e.collaborator("writer"), e.collaborator("writer"), e.collaborator("writer")
	r := review
	r.BlockSelfApproval = true
	e.environment("production", r, e.owner.name, author.name, matched.name, reopener.name)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	e.commit(e.repo, "feature", map[string]string{ciPath: deployWorkflow})
	pr := &model.PullRequest{RepoID: e.repo.ID, AuthorID: author.id, Title: "t", State: model.PRStateOpen, HeadBranch: "feature", BaseBranch: "main"}
	if err := store.NewPullStore(e.db).Create(testCtx, pr); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `WITH a AS (INSERT INTO imported_authors (repo_id, host, account_id, login, offered_to) VALUES ($1, 'h.test', '1', 'octo', $2) RETURNING id)
		UPDATE pull_requests SET imported_author_id = (SELECT id FROM a) WHERE id = $3`, e.repo.ID, matched.id, pr.ID)

	run := e.reopen(pr, reopener.id)
	if run.TriggerUserID == nil || *run.TriggerUserID != reopener.id {
		t.Errorf("the run was started by %v, want the reopener %d", run.TriggerUserID, reopener.id)
	}
	e.finish(run, "build", model.CIStatusSuccess)
	for name, id := range map[string]int64{"who reopened it": reopener.id, "the author": author.id, "the matched account": matched.id} {
		if err := e.decide(testCtx, run, id, model.DeploymentApproved); !errors.Is(err, service.ErrReviewOwnRun) {
			t.Errorf("%s approved: %v", name, err)
		}
	}
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); err != nil {
		t.Errorf("someone else: %v", err)
	}
}

func (e *gateEnv) reopen(pr *model.PullRequest, userID int64) model.WorkflowRun {
	e.t.Helper()
	for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
		if _, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, pr.Number, state, userID); err != nil {
			e.t.Fatal(err)
		}
	}
	for deadline := time.Now().Add(5 * time.Second); len(e.runs()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatal("reopening started no run")
		}
	}
	return e.onlyRun()
}

func TestReview_TheStarterCannotApproveWhereTheRuleSaysSo(t *testing.T) {
	e := newGateEnv(t)
	other := e.collaborator("writer")
	r := review
	r.BlockSelfApproval = true
	e.environment("production", r, e.owner.name, other.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); !errors.Is(err, service.ErrReviewOwnRun) {
		t.Errorf("the pusher approved: %v", err)
	}
	if err := e.svcs.WorkflowRun.Cancel(testCtx, e.repo, run.Number, other.id); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, other.id, false); err != nil {
		t.Fatal(err)
	}
	e.finish(run, "build", model.CIStatusSuccess)
	for name, id := range map[string]int64{"the pusher": e.owner.id, "who re-ran it": other.id} {
		if err := e.decide(testCtx, run, id, model.DeploymentApproved); !errors.Is(err, service.ErrReviewOwnRun) {
			t.Errorf("%s approved: %v", name, err)
		}
	}
	if err := e.decide(testCtx, run, other.id, model.DeploymentRejected); err != nil {
		t.Errorf("rejecting an own run: %v", err)
	}
}

func TestReview_AReviewerWhoLostAccessCannotDecide(t *testing.T) {
	e := newGateEnv(t)
	reviewer := e.collaborator("reader")
	testutil.Exec(t, e.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.repo.ID)
	e.repo.Private = true
	e.environment("production", review, reviewer.name)
	run := e.atGate("main")
	if err := e.svcs.Repo.RemoveCollaborator(testCtx, e.repo, e.owner.id, reviewer.id); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(testCtx, run, reviewer.id, model.DeploymentApproved); !errors.Is(err, service.ErrReviewForbidden) {
		t.Errorf("err = %v", err)
	}
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, waitingForReview)
}

func TestReview_AWorkflowTokenNeverDecides(t *testing.T) {
	e := newGateEnv(t)
	r := review
	r.AllowAdminBypass = true
	e.environment("production", r, e.owner.name)
	run := e.atGate("main")
	bot := e.actionsBot()
	testutil.Exec(t, e.db, `INSERT INTO ci_environment_reviewers (environment_id, user_id) SELECT id, $2 FROM ci_environments WHERE repo_id = $1`, e.repo.ID, bot)
	ctx := jobgrant.With(testCtx, jobgrant.Grant{RepoID: e.repo.ID, JobID: e.job(run, "build").ID, BotID: bot, RepoReadable: true,
		Permissions: jobgrant.All(jobgrant.Write)}, jobgrant.AccessWrite)
	for _, id := range []int64{bot, e.owner.id} {
		for _, d := range []model.DeploymentDecision{model.DeploymentApproved, model.DeploymentRejected, model.DeploymentBypassed} {
			if err := e.decide(ctx, run, id, d); !errors.Is(err, service.ErrReviewForbidden) {
				t.Errorf("%s as %d: %v", d, id, err)
			}
		}
	}
}

func TestReview_AStaleAttemptIsRefusedAndARerunAsksAgain(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); err != nil {
		t.Fatal(err)
	}
	e.finish(run, "deploy", model.CIStatusFailure)
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, true); err != nil {
		t.Fatal(err)
	}
	e.want(run, model.CIStatusWaiting, "deploy", model.CIStatusWaiting, waitingForReview)
	err := e.svcs.WorkflowRun.ReviewDeployment(testCtx, e.repo, run.Number, e.owner.id,
		service.DeploymentDecisionInput{Environment: "production", Attempt: 1, Decision: model.DeploymentApproved})
	if !errors.Is(err, service.ErrReviewStale) {
		t.Errorf("err = %v", err)
	}
}

func TestReview_OneApprovalReleasesEveryJobOfTheEnvironment(t *testing.T) {
	const workflow = "on: push\njobs:\n  migrate:\n    runs-on: linux\n    environment: production\n    steps:\n      - run: x\n" +
		"  seed:\n    runs-on: linux\n    environment: PRODUCTION\n    steps:\n      - run: x\n" +
		"  deploy:\n    runs-on: linux\n    needs: [migrate, seed]\n    environment: production\n    steps:\n      - run: x\n" +
		"  docs:\n    runs-on: linux\n    environment: docs\n    steps:\n      - run: x\n"
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	e.environment("docs", review, e.owner.name)
	run := e.push("main", workflow)
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); err != nil {
		t.Fatal(err)
	}
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"migrate": model.CIStatusQueued, "seed": model.CIStatusQueued,
		"deploy": model.CIStatusWaiting, "docs": model.CIStatusWaiting})
	e.finish(run, "migrate", model.CIStatusSuccess)
	e.finish(run, "seed", model.CIStatusSuccess)
	wantJobs(t, e.jobs(run), map[string]model.CIStatus{"migrate": model.CIStatusSuccess, "seed": model.CIStatusSuccess,
		"deploy": model.CIStatusQueued, "docs": model.CIStatusWaiting})
}

func TestReview_AnAdministratorBypasses(t *testing.T) {
	e := newGateEnv(t)
	admin, reviewer := e.collaborator("admin"), e.collaborator("writer")
	r := review
	r.WaitMinutes = 30
	e.environment("production", r, reviewer.name)
	run := e.atGate("main")
	if err := e.decide(testCtx, run, admin.id, model.DeploymentBypassed); !errors.Is(err, service.ErrReviewForbidden) {
		t.Errorf("bypassed with the switch off: %v", err)
	}
	r.AllowAdminBypass = true
	e.environment("production", r, reviewer.name)
	if err := e.decide(testCtx, run, reviewer.id, model.DeploymentBypassed); !errors.Is(err, service.ErrReviewForbidden) {
		t.Errorf("a writer bypassed: %v", err)
	}
	if err := e.decide(testCtx, run, reviewer.id, model.DeploymentApproved); err != nil {
		t.Fatal(err)
	}
	if err := e.decide(testCtx, run, admin.id, model.DeploymentBypassed); err != nil {
		t.Fatalf("bypass of the timer after an approval: %v", err)
	}
	e.want(run, model.CIStatusRunning, "deploy", model.CIStatusQueued, "")
	if got := e.reviews(run); len(got) != 2 || got[1].Decision != model.DeploymentBypassed {
		t.Errorf("reviews = %+v", got)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND actor_id = $2`, model.AuditActionCIEnvironmentBypass, admin.id).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d audit events (%v)", n, err)
	}
}

func TestReview_ABypassNeverPassesTheBranchRule(t *testing.T) {
	e := newGateEnv(t)
	r := review
	r.AllowAdminBypass = true
	e.environment("production", r, e.owner.name)
	run := e.atGate("main")
	testutil.Exec(t, e.db, `UPDATE ci_environments SET restrict_refs = TRUE WHERE repo_id = $1`, e.repo.ID)
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentBypassed); err != nil {
		t.Fatal(err)
	}
	e.want(run, model.CIStatusFailure, "deploy", model.CIStatusFailure, "branch main may not deploy to production")
}

func TestReview_WithCIOffOnlyRejecting(t *testing.T) {
	e := newGateEnv(t)
	e.environment("production", review, e.owner.name)
	run := e.atGate("main")
	testutil.Exec(t, e.db, `UPDATE repositories SET ci_enabled = FALSE WHERE id = $1`, e.repo.ID)
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentApproved); !errors.Is(err, service.ErrCIDisabled) {
		t.Errorf("err = %v", err)
	}
	if err := e.decide(testCtx, run, e.owner.id, model.DeploymentRejected); err != nil {
		t.Error(err)
	}
}

func TestReview_ALongCommentIsRefused(t *testing.T) {
	e := newGateEnv(t)
	err := e.svcs.WorkflowRun.ReviewDeployment(testCtx, e.repo, 1, e.owner.id,
		service.DeploymentDecisionInput{Decision: model.DeploymentApproved, Comment: strings.Repeat("ä", service.MaxReviewComment+1)})
	if !errors.Is(err, service.ErrReviewComment) {
		t.Errorf("err = %v", err)
	}
}

func TestReview_NotifiesTheReviewersOnce(t *testing.T) {
	e := newGateEnv(t)
	reviewer, stranger := e.collaborator("reader"), e.collaborator("reader")
	r := review
	r.BlockSelfApproval = true
	e.environment("production", r, reviewer.name, stranger.name, e.owner.name)
	testutil.Exec(t, e.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.repo.ID)
	if err := e.svcs.Repo.RemoveCollaborator(testCtx, e.repo, e.owner.id, stranger.id); err != nil {
		t.Fatal(err)
	}
	run := e.push("main", "name: Deploy\non: push\njobs:\n  a:\n    runs-on: linux\n    environment: production\n    steps:\n      - run: x\n"+
		"  b:\n    runs-on: linux\n    environment: production\n    steps:\n      - run: x\n")
	e.sweep(0)
	got := waitForNotifs(t, e.db, reviewer.id, model.NotifDeploymentReview, 1)
	if len(got) != 1 || got[0].SubjectID != int64(run.Number) || got[0].SubjectTitle != "production · Deploy on main" {
		t.Fatalf("notifications = %+v", got)
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(notifsOf(t, e.db, reviewer.id, model.NotifDeploymentReview)); n != 1 {
		t.Errorf("%d notifications for two jobs", n)
	}
	for name, id := range map[string]int64{"without access": stranger.id, "who started the run": e.owner.id} {
		if n := len(notifsOf(t, e.db, id, model.NotifDeploymentReview)); n != 0 {
			t.Errorf("a reviewer %s got %d", name, n)
		}
	}
}
