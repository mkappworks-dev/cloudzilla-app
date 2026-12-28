package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func allLevels(l model.ContributionLevel) model.ContributionLevels {
	return model.ContributionLevels{PullRequests: l, Issues: l, Discussions: l, Comments: l}
}

func (e *ciEnv) setLevels(l model.ContributionLevels) {
	e.t.Helper()
	e.must(e.svcs.Contribution.SetLevels(testCtx, e.repo.ID, l))
}

func (e *ciEnv) approve(a model.BranchAllowance) {
	e.t.Helper()
	if added, err := store.NewContributionStore(e.db).AddApproved(testCtx, e.repo.ID, a, e.owner.id); err != nil || !added {
		e.t.Fatalf("approve: %v, %v", added, err)
	}
}

func (e *ciEnv) teamOf(u ciUser) int64 {
	e.t.Helper()
	suffix := testutil.UniqueSuffix(e.t)
	var org, team int64
	e.must(e.db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, "org_"+suffix).Scan(&org))
	e.must(e.db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Core', 'core') RETURNING id`, org).Scan(&team))
	e.exec(`INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, team, u.id)
	return team
}

func TestContributionCheck_EachLevelLetsThroughItsPeople(t *testing.T) {
	e := newCIEnv(t, nil)
	stranger, reader, writer := e.user(), e.role(e.repo, model.RoleReader), e.role(e.repo, model.RoleWriter)
	approved, onTeam := e.user(), e.user()
	e.approve(model.BranchAllowance{UserID: &approved.id})
	team := e.teamOf(onTeam)
	e.approve(model.BranchAllowance{TeamID: &team})
	superadmin := ciUser{id: testutil.SeedSuperadmin(t, e.db, testutil.UniqueSuffix(t))}
	bot := ciUser{id: e.actionsBot()}
	grant := jobgrant.Grant{RepoID: e.repo.ID, BotID: bot.id, RepoReadable: true}

	type want struct{ everyone, approved, writers bool }
	people := []struct {
		name string
		ctx  func() context.Context
		who  ciUser
		want want
	}{
		{"stranger", nil, stranger, want{true, false, false}},
		{"reader", nil, reader, want{true, false, false}},
		{"approved account", nil, approved, want{true, true, false}},
		{"approved through a team", nil, onTeam, want{true, true, false}},
		{"writer", nil, writer, want{true, true, true}},
		{"owner", nil, e.owner, want{true, true, true}},
		{"superadmin outside admin mode", nil, superadmin, want{true, false, false}},
		{"superadmin in admin mode", func() context.Context {
			ctx, _ := adminmode.With(testCtx, superadmin.id, time.Now().Add(time.Hour))
			return ctx
		}, superadmin, want{true, true, true}},
		{"Workflow token that may write", func() context.Context { return jobgrant.With(testCtx, grant, jobgrant.AccessWrite) }, bot, want{true, true, true}},
		{"Workflow token that only reads", func() context.Context { return jobgrant.With(testCtx, grant, jobgrant.AccessRead) }, bot, want{true, false, false}},
	}
	issue := func(number int, author int64) (id int64) {
		e.must(e.db.QueryRow(`INSERT INTO issues (repo_id, number, author_id, title, body) VALUES ($1, $2, $3, 't', '') RETURNING id`, e.repo.ID, number, author).Scan(&id))
		return id
	}
	other, own := issue(1, e.user().id), map[int64]int64{}
	for i, p := range people {
		own[p.who.id] = issue(i+2, p.who.id)
	}
	actions := []model.ContributionAction{model.ContributePulls, model.ContributeIssues, model.ContributeDiscussions, model.ContributeComments}
	for _, level := range []model.ContributionLevel{model.ContributionEveryone, model.ContributionApproved, model.ContributionWriters} {
		e.setLevels(allLevels(level))
		for _, p := range people {
			ctx := testCtx
			if p.ctx != nil {
				ctx = p.ctx()
			}
			passes := map[model.ContributionLevel]bool{
				model.ContributionEveryone: p.want.everyone, model.ContributionApproved: p.want.approved, model.ContributionWriters: p.want.writers,
			}[level]
			for _, action := range actions {
				err := e.svcs.Contribution.Check(ctx, e.repo, p.who.id, action)
				var refused *service.ContributionRefused
				if passes && err != nil || !passes && (!errors.As(err, &refused) || refused.Level != level || refused.Action != action) {
					t.Errorf("%s, %s at %s: %v, want pass = %v", p.name, action, level, err, passes)
				}
			}
			if err := e.svcs.Contribution.CheckComment(ctx, e.repo, p.who.id, model.CommentSubject{Kind: model.OnIssue, ID: own[p.who.id]}); err != nil {
				t.Errorf("%s commenting on their own at %s: %v", p.name, level, err)
			}
			if err := e.svcs.Contribution.CheckComment(ctx, e.repo, p.who.id, model.CommentSubject{Kind: model.OnIssue, ID: other}); (err == nil) != passes {
				t.Errorf("%s commenting on another's at %s: %v", p.name, level, err)
			}
		}
	}
}

func TestContributionCheck_DefaultsAreWhatTheCodeDidBefore(t *testing.T) {
	e := newCIEnv(t, nil)
	stranger := e.user()
	for action, passes := range map[model.ContributionAction]bool{
		model.ContributePulls: true, model.ContributeIssues: true, model.ContributeDiscussions: false, model.ContributeComments: true,
	} {
		if err := e.svcs.Contribution.Check(testCtx, e.repo, stranger.id, action); (err == nil) != passes {
			t.Errorf("%s: %v", action, err)
		}
	}
	e.exec(`INSERT INTO repo_contribution_levels (repo_id) VALUES ($1)`, e.repo.ID)
	if l, err := e.svcs.Contribution.Levels(testCtx, e.repo.ID); err != nil || l != model.DefaultContributionLevels() {
		t.Errorf("the column defaults are %+v, %v", l, err)
	}
}

func TestContributionCheck_AdminModeIsRecordedOnlyWhenItWasNeeded(t *testing.T) {
	e := newCIEnv(t, nil)
	admin := testutil.SeedSuperadmin(t, e.db, testutil.UniqueSuffix(t))
	e.setLevels(allLevels(model.ContributionApproved))
	fresh := func() (context.Context, *adminmode.State) {
		return adminmode.With(testCtx, admin, time.Now().Add(time.Hour))
	}

	ctx, st := fresh()
	if err := e.svcs.Contribution.WouldRefuse(ctx, e.repo, &admin, model.ContributePulls); err != nil || st.Used() {
		t.Errorf("showing the button: %v, used = %v", err, st.Used())
	}
	if err := e.svcs.Contribution.Check(ctx, e.repo, admin, model.ContributePulls); err != nil || !st.Used() {
		t.Errorf("opening: %v, used = %v", err, st.Used())
	}
	e.approve(model.BranchAllowance{UserID: &admin})
	ctx, st = fresh()
	if err := e.svcs.Contribution.Check(ctx, e.repo, admin, model.ContributePulls); err != nil || st.Used() {
		t.Errorf("an approved superadmin needs no override: %v, used = %v", err, st.Used())
	}
}

func TestContributionCheck_AFailedLookupRefuses(t *testing.T) {
	e := newCIEnv(t, nil)
	ctx, cancel := context.WithCancel(testCtx)
	cancel()
	if err := e.svcs.Contribution.Check(ctx, e.repo, e.owner.id, model.ContributePulls); !errors.Is(err, service.ErrContributionCheckFailed) {
		t.Errorf("err = %v", err)
	}
}
