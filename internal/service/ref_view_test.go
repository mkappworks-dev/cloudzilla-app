package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type privateRefs struct {
	*ciEnv
	lists   *store.InviteListStore
	list    *model.InviteList
	creator ciUser
	// main holds base; secret holds base and hidden, and is private.
	base, hidden plumbing.Hash
}

func (e *ciEnv) role(repo *model.Repository, role model.Role) ciUser {
	e.t.Helper()
	u := e.user()
	if err := store.NewRepoStore(e.db).AddPermission(testCtx, repo.ID, u.id, string(role)); err != nil {
		e.t.Fatal(err)
	}
	return u
}

func newPrivateRefs(t *testing.T) *privateRefs {
	t.Helper()
	e := newCIEnv(t, nil)
	p := &privateRefs{ciEnv: e, lists: store.NewInviteListStore(e.db), creator: e.role(e.repo, model.RoleWriter)}
	st := e.git(e.repo).Storer
	p.base = testutil.WriteCommit(t, st, "base")
	p.hidden = testutil.WriteCommit(t, st, "hidden", p.base)
	e.setRef(e.repo, "refs/heads/main", p.base)
	p.list = p.newList(p.creator)
	p.makePrivate("secret", p.list)
	e.setRef(e.repo, "refs/heads/secret", p.hidden)
	return p
}

func (p *privateRefs) newList(creator ciUser) *model.InviteList {
	p.t.Helper()
	l, err := p.lists.Create(testCtx, p.repo.ID, creator.id)
	if err != nil {
		p.t.Fatal(err)
	}
	return l
}

func (p *privateRefs) makePrivate(branch string, l *model.InviteList) {
	p.t.Helper()
	if _, err := p.lists.AddBranch(testCtx, p.repo.ID, branch, l.ID, l.CreatedBy); err != nil {
		p.t.Fatal(err)
	}
}

func (p *privateRefs) invite(u ciUser) ciUser {
	p.t.Helper()
	if _, err := p.lists.AddMember(testCtx, p.list.ID, u.id, p.creator.id); err != nil {
		p.t.Fatal(err)
	}
	return u
}

func (p *privateRefs) view(ctx context.Context, viewer *int64) service.RefView {
	p.t.Helper()
	v, err := p.svcs.RefAccess.View(ctx, p.repo, viewer)
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

func (p *privateRefs) wantCommit(name string, v service.RefView, sha plumbing.Hash, want bool) {
	p.t.Helper()
	got, err := v.SeesCommit(testCtx, sha)
	if err != nil || got != want {
		p.t.Errorf("%s: SeesCommit = %v, %v, want %v", name, got, err, want)
	}
}

func TestRefView_ZeroValueSeesNothing(t *testing.T) {
	var v service.RefView
	sees, err := v.SeesCommit(testCtx, plumbing.NewHash("1111111111111111111111111111111111111111"))
	if err != nil || sees || v.SeesBranch("main") || v.SeesPull(&model.PullRequest{Lists: &model.PullLists{}}) {
		t.Error("the zero RefView sees something")
	}
}

func TestRefView_WhoSeesAPrivateBranch(t *testing.T) {
	p := newPrivateRefs(t)
	superadmin := ciUser{id: testutil.SeedSuperadmin(t, p.db, testutil.UniqueSuffix(t))}
	inAdminMode, _ := adminmode.With(testCtx, superadmin.id, time.Now().Add(time.Hour))
	reader := p.role(p.repo, model.RoleReader)
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		viewer *int64
		want   bool
	}{
		{"signed out or a deploy key", testCtx, nil, false},
		{"signed in", testCtx, new(p.user().id), false},
		{"reader", testCtx, &reader.id, false},
		{"uninvited writer", testCtx, new(p.role(p.repo, model.RoleWriter).id), false},
		{"invited reader", testCtx, new(p.invite(p.role(p.repo, model.RoleReader)).id), true},
		{"creator", testCtx, &p.creator.id, true},
		{"administrator", testCtx, new(p.role(p.repo, model.RoleAdmin).id), true},
		{"owner", testCtx, &p.owner.id, true},
		{"superadmin", testCtx, &superadmin.id, false},
		{"superadmin in admin mode", inAdminMode, &superadmin.id, true},
		{"somebody else's admin mode", inAdminMode, &reader.id, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := p.view(tc.ctx, tc.viewer)
			if got := v.SeesBranch("secret"); got != tc.want {
				t.Errorf("SeesBranch = %v, want %v", got, tc.want)
			}
			if !v.SeesBranch("main") {
				t.Error("main is hidden")
			}
			p.wantCommit(tc.name, v, p.hidden, tc.want)
			p.wantCommit(tc.name, v, p.base, true)
			list := p.list.ID
			for name, pull := range map[string]*model.PullLists{"head": {Head: &list}, "base": {Base: &list}} {
				if got := v.SeesPull(&model.PullRequest{RepoID: p.repo.ID, Lists: pull}); got != tc.want {
					t.Errorf("SeesPull with a private %s = %v, want %v", name, got, tc.want)
				}
			}
			if !v.SeesPull(&model.PullRequest{RepoID: p.repo.ID, Lists: &model.PullLists{}}) {
				t.Error("a visible pull request is hidden")
			}
		})
	}
}

func TestRefView_OrganizationOwner(t *testing.T) {
	p := newPrivateRefs(t)
	owner, member := p.user(), p.user()
	org, err := p.svcs.Org.Create(testCtx, owner.id, "org-"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, p.db, org.ID)
	if err := p.svcs.Org.AddMember(testCtx, org.ID, owner.id, member.id, model.OrgRoleMember); err != nil {
		t.Fatal(err)
	}
	if p.repo, err = p.svcs.Org.CreateRepo(testCtx, org.ID, owner.id, "held", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatal(err)
	}
	p.makePrivate("secret", p.newList(p.creator))
	if !p.view(testCtx, &owner.id).SeesBranch("secret") {
		t.Error("an organization owner doesn't see it")
	}
	if p.view(testCtx, &member.id).SeesBranch("secret") {
		t.Error("an organization member sees it")
	}
}

func TestRefView_AnInviteSleepsWithoutRepositoryAccess(t *testing.T) {
	p := newPrivateRefs(t)
	p.setPrivate(p.repo, true)
	invited := p.invite(p.role(p.repo, model.RoleReader))
	repos := store.NewRepoStore(p.db)
	for _, u := range []ciUser{invited, p.creator} {
		if !p.view(testCtx, &u.id).SeesBranch("secret") {
			t.Fatal("hidden before access was lost")
		}
		if err := repos.RemovePermission(testCtx, p.repo.ID, u.id); err != nil {
			t.Fatal(err)
		}
		if p.view(testCtx, &u.id).SeesBranch("secret") {
			t.Error("still visible without repository access")
		}
		if err := repos.AddPermission(testCtx, p.repo.ID, u.id, string(model.RoleReader)); err != nil {
			t.Fatal(err)
		}
		if !p.view(testCtx, &u.id).SeesBranch("secret") {
			t.Error("the invite didn't wake up")
		}
	}
}

func TestRefView_WhichCommitsOpen(t *testing.T) {
	p := newPrivateRefs(t)
	st := p.git(p.repo).Storer
	reader := p.view(testCtx, nil)
	manager := p.view(testCtx, &p.owner.id)

	left := testutil.WriteCommit(t, st, "left behind by a force-push", p.base)
	p.wantCommit("dangling, reader", reader, left, false)
	p.wantCommit("dangling, creator", p.view(testCtx, &p.creator.id), left, false)
	p.wantCommit("dangling, manager", manager, left, true)

	tagged := testutil.WriteCommit(t, st, "tagged", p.base)
	p.setRef(p.repo, "refs/tags/v1", tagged)
	p.wantCommit("under a tag", reader, tagged, true)

	other := p.newList(p.creator)
	p.makePrivate("other", other)
	p.setRef(p.repo, "refs/heads/other", testutil.WriteCommit(t, st, "other", p.hidden))
	p.wantCommit("on two private branches", p.view(testCtx, nil), p.hidden, false)
	p.setRef(p.repo, "refs/heads/release", testutil.WriteCommit(t, st, "merge", p.base, p.hidden))
	p.wantCommit("on a private and a visible branch", p.view(testCtx, nil), p.hidden, true)

	missing := plumbing.NewHash("1111111111111111111111111111111111111111")
	p.wantCommit("not stored", reader, missing, false)
}

func TestRefView_PullRequestsVouchForTheirHeads(t *testing.T) {
	p := newPrivateRefs(t)
	st := p.git(p.repo).Storer
	pulls := store.NewPullStore(p.db)
	open := func(head string, sha plumbing.Hash) *model.PullRequest {
		pr := &model.PullRequest{RepoID: p.repo.ID, AuthorID: p.creator.id, Title: head, State: model.PRStateOpen, HeadBranch: head, BaseBranch: "main", HeadSHA: sha.String()}
		if err := pulls.Create(testCtx, pr); err != nil {
			t.Fatal(err)
		}
		return pr
	}
	first := testutil.WriteCommit(t, st, "first head", p.base)
	second := testutil.WriteCommit(t, st, "second head", p.base)
	pr := open("feat", first)
	if err := pulls.UpdateHeadSHAByBranch(testCtx, p.repo.ID, "feat", second.String()); err != nil {
		t.Fatal(err)
	}
	reader := p.view(testCtx, nil)
	p.wantCommit("current head", reader, second, true)
	p.wantCommit("head before the force-push", reader, first, true)

	fork := testutil.WriteCommit(t, st, "fork parent", p.base)
	p.setRef(p.repo, string(service.PullHeadRef(pr.Number)), testutil.WriteCommit(t, st, "fork head", fork))
	p.wantCommit("under refs/pull/N/head", reader, fork, true)
	queued := testutil.WriteCommit(t, st, "queue commit", p.base)
	p.setRef(p.repo, string(service.QueueRef(pr.Number)), queued)
	p.wantCommit("under refs/queue/N", reader, queued, true)

	hidden := open("secret", p.hidden)
	p.setRef(p.repo, string(service.PullHeadRef(hidden.Number)), p.hidden)
	p.exec(`UPDATE pull_requests SET head_list_id = $2 WHERE id = $1`, hidden.ID, p.list.ID)
	p.wantCommit("head of a hidden pull request", reader, p.hidden, false)
	hiddenQueued := testutil.WriteCommit(t, st, "hidden queue commit", p.base)
	p.setRef(p.repo, string(service.QueueRef(hidden.Number)), hiddenQueued)
	p.wantCommit("queue commit of a hidden pull request", reader, hiddenQueued, false)
	if _, _, err := p.svcs.Code.ResolveRef(testCtx, reader, string(service.QueueRef(hidden.Number))); !errors.Is(err, service.ErrRefNotFound) {
		t.Errorf("a hidden pull request's queue ref: %v, want ErrRefNotFound", err)
	}
	if c, _, err := p.svcs.Code.ResolveRef(testCtx, reader, string(service.QueueRef(pr.Number))); err != nil || c.Hash != queued {
		t.Errorf("a visible pull request's queue ref: %v, %v", c, err)
	}

	p.exec(`INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, submitted_at, commit_sha, reviewed_sha, reviewed_base_sha)
	        VALUES ($1, $2, $3, 'x', 'commented', NOW(), $4, $4, $4)`, pr.ID, p.repo.ID, p.creator.id, p.hidden.String())
	p.wantCommit("a hidden SHA claimed by a review", reader, p.hidden, false)
}

func TestRefView_SeesPullNeedsTheListsLoadedAndTheSameRepository(t *testing.T) {
	p := newPrivateRefs(t)
	if p.view(testCtx, nil).SeesPull(&model.PullRequest{RepoID: p.repo.ID}) {
		t.Error("a pull request whose lists were never read is visible")
	}
	if p.view(testCtx, &p.owner.id).SeesPull(&model.PullRequest{RepoID: p.repo.ID + 1, Lists: &model.PullLists{}}) {
		t.Error("a pull request of another repository is visible")
	}
}

func TestRefAccess_AFailedLookupIsAnError(t *testing.T) {
	p := newPrivateRefs(t)
	ctx, cancel := context.WithCancel(testCtx)
	cancel()
	v, err := p.svcs.RefAccess.View(ctx, p.repo, nil)
	if err == nil || v.SeesBranch("main") {
		t.Errorf("View = %+v, %v, want an error and a view of nothing", v, err)
	}
	if _, err := p.svcs.RefAccess.View(testCtx, &model.Repository{ID: -1}, nil); err == nil {
		t.Error("a repository that isn't there has a view")
	}
}

func TestRefAccess_WithoutPrivateBranchesOneQueryAndNoWalk(t *testing.T) {
	db, queries := testutil.OpenCountingTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, suffix)
	id := testutil.SeedRepo(t, db, owner, "testuser_"+suffix, suffix)
	repo, err := store.NewRepoStore(db).GetByID(testCtx, id)
	if err != nil {
		t.Fatal(err)
	}
	// There is no repository on disk, so a walk would fail.
	svcs := service.New(store.New(db), &config.Config{Git: config.GitConfig{ReposRoot: t.TempDir()}})
	before := queries.Count()
	v, err := svcs.RefAccess.View(testCtx, repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if !v.SeesBranch("any") || !v.SeesPull(&model.PullRequest{RepoID: id}) {
			t.Fatal("something is hidden")
		}
	}
	if sees, err := v.SeesCommit(testCtx, plumbing.NewHash("1111111111111111111111111111111111111111")); err != nil || !sees {
		t.Fatalf("SeesCommit = %v, %v", sees, err)
	}
	if n := queries.Count() - before; n != 1 {
		t.Errorf("%d queries, want 1", n)
	}
}

func TestInviteListStore_OneLiveRowPerName(t *testing.T) {
	p := newPrivateRefs(t)
	if _, err := p.lists.AddBranch(testCtx, p.repo.ID, "secret", p.list.ID, &p.creator.id); err != store.ErrBranchAlreadyPrivate {
		t.Errorf("a second live row: %v", err)
	}
	p.exec(`UPDATE private_branches SET deleted_at = NOW() WHERE repo_id = $1`, p.repo.ID)
	if _, err := p.lists.AddBranch(testCtx, p.repo.ID, "secret", p.list.ID, &p.creator.id); err != nil {
		t.Errorf("after the branch was deleted: %v", err)
	}
}
