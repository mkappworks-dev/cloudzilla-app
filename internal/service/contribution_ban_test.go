package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *ciEnv) ban(repo *model.Repository, by, who ciUser) error {
	_, err := e.svcs.Contribution.Ban(testCtx, repo, by.id, by.name, who.name, false)
	return err
}

func (e *ciEnv) mustBan(who ciUser) {
	e.t.Helper()
	if err := e.ban(e.repo, e.owner, who); err != nil {
		e.t.Fatal(err)
	}
}

func TestBan_LeavesAWriterOrAdminTheReaderRole(t *testing.T) {
	e := newCIEnv(t, nil)
	reader := e.role(e.repo, model.RoleReader)
	for _, role := range []model.Role{model.RoleWriter, model.RoleAdmin} {
		u := e.role(e.repo, role)
		if !e.svcs.Repo.CanWrite(testCtx, e.repo, u.id) {
			t.Fatalf("%s can't write before the ban", role)
		}
		issue, err := e.svcs.Issue.Create(testCtx, e.repo.OwnerName, e.repo.Name, e.owner.id, "Private", "", "private")
		if err != nil {
			t.Fatal(err)
		}
		listed := func() bool {
			issues, err := e.svcs.Issue.List(testCtx, e.repo.OwnerName, e.repo.Name, &u.id)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range issues {
				if i.ID == issue.ID {
					return true
				}
			}
			return false
		}
		if !listed() {
			t.Fatalf("%s isn't shown the private issue before the ban", role)
		}
		e.mustBan(u)
		if e.svcs.Repo.CanWrite(testCtx, e.repo, u.id) || e.svcs.Repo.CanManage(testCtx, e.repo, u.id) {
			t.Errorf("a banned %s still writes or manages", role)
		}
		e.setPrivate(e.repo, true)
		if !e.svcs.Repo.CanRead(testCtx, e.repo, &u.id) {
			t.Errorf("a banned %s can't read the private repository", role)
		}
		e.setPrivate(e.repo, false)
		if listed() {
			t.Errorf("a banned %s is shown a private issue", role)
		}
		if err := e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, u.id); err != nil {
			t.Fatal(err)
		}
		if !e.svcs.Repo.CanWrite(testCtx, e.repo, u.id) {
			t.Errorf("%s didn't get the role back", role)
		}
	}
	e.mustBan(reader)
}

func TestBan_StopsATeamsRole(t *testing.T) {
	e := newCIEnv(t, nil)
	u := e.user()
	team := e.teamOf(u)
	testutil.Exec(t, e.db, `INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'writer')`, team, e.repo.ID)
	if !e.svcs.Repo.CanWrite(testCtx, e.repo, u.id) {
		t.Fatal("the team gives no role")
	}
	e.mustBan(u)
	if e.svcs.Repo.CanWrite(testCtx, e.repo, u.id) {
		t.Error("a banned member writes by the team")
	}
}

func TestBan_WhoMayBanWhom(t *testing.T) {
	e := newCIEnv(t, nil)
	admin, other, writer, stranger := e.role(e.repo, model.RoleAdmin), e.role(e.repo, model.RoleAdmin), e.role(e.repo, model.RoleWriter), e.user()

	for name, tc := range map[string]struct {
		by, who ciUser
		want    error
	}{
		"a writer bans nobody":             {writer, stranger, service.ErrForbidden},
		"a stranger bans nobody":           {stranger, writer, service.ErrForbidden},
		"nobody bans themselves":           {admin, admin, service.ErrBanSelf},
		"the owner doesn't either":         {e.owner, e.owner, service.ErrBanSelf},
		"nobody bans the owner":            {admin, e.owner, service.ErrBanOwner},
		"an admin can't ban an admin":      {admin, other, service.ErrBanAdmin},
		"an admin bans a writer":           {admin, writer, nil},
		"an admin bans a stranger":         {admin, stranger, nil},
		"the owner bans an admin":          {e.owner, other, nil},
		"an unknown name is said to be so": {admin, ciUser{name: "no-such-person"}, service.ContributionProblem("There is no user no-such-person here.")},
	} {
		if err := e.ban(e.repo, tc.by, tc.who); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		testutil.Exec(t, e.db, `DELETE FROM repo_bans WHERE repo_id = $1`, e.repo.ID)
	}

	e.mustBan(other)
	if err := e.svcs.Contribution.Unban(testCtx, e.repo, admin.id, admin.name, other.id); !errors.Is(err, service.ErrBanAdmin) {
		t.Errorf("an admin lifted the ban of an admin: %v", err)
	}
	if err := e.svcs.Contribution.Unban(testCtx, e.repo, other.id, other.name, other.id); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("a banned admin lifted their own ban: %v", err)
	}
}

func TestBan_OrganizationOwnersCantBeBanned(t *testing.T) {
	e := newCIEnv(t, nil)
	second := e.user()
	org, err := e.svcs.Org.Create(testCtx, e.owner.id, "org-"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, org.ID, second.id)
	testutil.Exec(t, e.db, `UPDATE repositories SET org_id = $2, owner_id = NULL, owner_name = $3 WHERE id = $1`, e.repo.ID, org.ID, org.Name)
	repo, err := store.NewRepoStore(e.db).GetByID(testCtx, e.repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ban(repo, e.owner, second); !errors.Is(err, service.ErrBanOwner) {
		t.Errorf("an organization's owner was banned: %v", err)
	}
}

func TestBan_TakesTheApprovalAwayAndIsAudited(t *testing.T) {
	e := newCIEnv(t, nil)
	u := e.user()
	e.approve(model.BranchAllowance{UserID: &u.id})
	e.mustBan(u)
	if approved, err := store.NewContributionStore(e.db).ListApproved(testCtx, e.repo.ID); err != nil || len(approved) != 0 {
		t.Errorf("still approved: %v %v", approved, err)
	}
	if added, err := e.svcs.Contribution.Ban(testCtx, e.repo, e.owner.id, e.owner.name, "@"+u.name, false); err != nil || added {
		t.Errorf("a second ban: %v %v", added, err)
	}
	bans, err := e.svcs.Contribution.Bans(testCtx, e.repo.ID)
	if err != nil || len(bans) != 1 || bans[0].Username != u.name || bans[0].BannedBy != e.owner.name {
		t.Errorf("bans: %+v %v", bans, err)
	}
	for range 2 {
		if err := e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, u.id); err != nil {
			t.Fatal(err)
		}
	}
	var banned, lifted int
	if err := e.db.QueryRow(`SELECT COUNT(*) FILTER (WHERE action = 'contributions.ban'), COUNT(*) FILTER (WHERE action = 'contributions.unban') FROM audit_log
		WHERE target_id = $1 AND metadata->>'username' = $2`, e.repo.ID, u.name).Scan(&banned, &lifted); err != nil || banned != 1 || lifted != 1 {
		t.Errorf("audited %d bans and %d lifts: %v", banned, lifted, err)
	}
}

func TestBan_OnlyAdminModeGetsABannedPersonThrough(t *testing.T) {
	e := newCIEnv(t, nil)
	u := e.role(e.repo, model.RoleWriter)
	e.mustBan(u)
	e.setLevels(allLevels(model.ContributionEveryone))
	for action := range map[model.ContributionAction]bool{model.ContributePulls: true, model.ContributeIssues: true, model.ContributeDiscussions: true, model.ContributeComments: true} {
		if err := e.svcs.Contribution.Check(testCtx, e.repo, u.id, action); !errors.Is(err, service.ErrBanned) {
			t.Errorf("a banned writer passed %v: %v", action, err)
		}
	}
	if err := e.svcs.Contribution.CheckBan(testCtx, e.repo, u.id); !errors.Is(err, service.ErrBanned) {
		t.Errorf("CheckBan: %v", err)
	}
	inAdminMode, _ := adminmode.With(testCtx, u.id, time.Now().Add(time.Hour))
	if err := e.svcs.Contribution.CheckBan(inAdminMode, e.repo, u.id); err != nil {
		t.Errorf("CheckBan in admin mode: %v", err)
	}
}

func TestBan_AForkStopsMovingItsPullRequestUntilTheBanIsLifted(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	testutil.Exec(t, e.db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'pull_request')`, e.repo.ID)
	deliveries := func() (n int) {
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id WHERE w.repo_id = $1`, e.repo.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	head := func() string {
		pr, err := store.NewPullStore(e.db).GetByID(testCtx, e.pull.ID)
		if err != nil {
			t.Fatal(err)
		}
		return pr.HeadSHA
	}
	push := func(by ciUser) string {
		old, err := e.git(e.fork).Reference(plumbing.NewBranchReferenceName("fix-x"), true)
		if err != nil {
			t.Fatal(err)
		}
		sha := e.commit(e.fork, "fix-x", map[string]string{"n.txt": time.Now().String()})
		e.svcs.Push.AfterPush(e.fork, e.git(e.fork), service.CloseActor{UserID: by.id, Username: by.name},
			[]*packp.Command{{Name: plumbing.NewBranchReferenceName("fix-x"), Old: old.Hash(), New: sha}}, nil, nil)
		return sha.String()
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for range 250 {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("never: %s", what)
	}
	stays := func(what string, do func()) {
		t.Helper()
		sha, runs, hooks := head(), len(e.runs()), deliveries()
		do()
		time.Sleep(400 * time.Millisecond)
		if head() != sha || len(e.runs()) != runs || deliveries() != hooks {
			t.Errorf("%s: head moved %v, %d new runs, %d new deliveries", what, head() != sha, len(e.runs())-runs, deliveries()-hooks)
		}
	}
	moves := func(what, sha string, runs, hooks int) {
		t.Helper()
		eventually(what, func() bool { return head() == sha && len(e.runs()) > runs && deliveries() > hooks })
	}

	friend := e.role(e.fork, model.RoleWriter)
	runs, hooks := len(e.runs()), deliveries()
	moves("a push before the ban", push(e.forker), runs, hooks)

	e.mustBan(e.forker)
	stays("a push by the banned author", func() { push(e.forker) })
	var last string
	stays("a push by a friend to the banned author's pull request", func() { last = push(friend) })
	runs, hooks = len(e.runs()), deliveries()
	if err := e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, e.forker.id); err != nil {
		t.Fatal(err)
	}
	moves("the ban lifted", last, runs, hooks)

	e.mustBan(friend)
	stays("a push by a banned friend", func() { last = push(friend) })
	e.mustBan(e.forker)
	stays("one of two bans lifted", func() { e.must(e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, e.forker.id)) })
	runs, hooks = len(e.runs()), deliveries()
	if err := e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, friend.id); err != nil {
		t.Fatal(err)
	}
	moves("the friend's ban lifted", last, runs, hooks)
}

func TestBan_ABannedReviewerDecidesNothing(t *testing.T) {
	e := newGateEnv(t)
	reviewer := e.role(e.repo, model.RoleReader)
	e.environment("production", model.CIEnvironmentRules{}, reviewer.name)
	run := e.atGate("main")
	e.mustBan(reviewer)
	err := e.svcs.WorkflowRun.ReviewDeployment(testCtx, e.repo, run.Number, reviewer.id, service.DeploymentDecisionInput{Environment: "production", Attempt: 1, Decision: model.DeploymentApproved})
	if !errors.Is(err, service.ErrBanned) {
		t.Errorf("a banned reviewer: %v", err)
	}
}

func TestBan_ReopeningLeavesTheHeadWhereItWas(t *testing.T) {
	e := newForkCIEnv(t)
	// Reopening starts Runs in the background, which deadlock with deleting the repository.
	t.Cleanup(func() { _ = concurrency.Wait(testCtx) })
	e.mustBan(e.forker)
	e.commit(e.fork, "fix-x", map[string]string{"n.txt": "n"})
	for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
		pr, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, state, e.owner.id)
		if err != nil {
			t.Fatal(err)
		}
		if pr.HeadSHA != e.forkSHA.String() {
			t.Errorf("%s: the head moved to %s", state, pr.HeadSHA)
		}
	}
}
