package router_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRefMove_AViewFromBeforeTheFirstPrivateBranchIsRefused(t *testing.T) {
	_, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	ownerID, writerID := testutil.SeedUser(t, db, "o"+suffix), testutil.SeedUser(t, db, "w"+suffix)
	repo, err := svc.Repo.Create(ctx, ownerID, "testuser_o"+suffix, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.NewRepoStore(db).AddPermission(ctx, repo.ID, writerID, "writer"); err != nil {
		t.Fatal(err)
	}
	branch := func(v service.RefView, name string) error { return svc.Code.CreateBranch(ctx, v, name, "main") }
	view, err := svc.RefAccess.View(ctx, repo, &writerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := branch(view, "before"); err != nil {
		t.Fatal(err)
	}

	lists := store.NewInviteListStore(db)
	list, err := lists.Create(ctx, repo.ID, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, repo.ID, "quiet", list.ID, &ownerID); err != nil {
		t.Fatal(err)
	}
	if err := branch(view, "after"); !errors.Is(err, service.ErrViewChanged) {
		t.Errorf("err = %v, want ErrViewChanged", err)
	}
	if svc.Code.HasBranch(ctx, service.FullView(repo), "after") {
		t.Error("the refused branch exists")
	}
	if view, err = svc.RefAccess.View(ctx, repo, &writerID); err != nil {
		t.Fatal(err)
	}
	if err := branch(view, "again"); err != nil {
		t.Errorf("with a new view: %v", err)
	}
}

func TestMakePrivate_WaitsForAPullRequestToAnotherRepository(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("offered", "main", p.strangerID)
	other := testutil.SeedRepo(t, p.db, p.repo.OwnerID, p.repo.OwnerName, testutil.UniqueSuffix(t))
	testutil.Exec(t, p.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, head_repo_id)
		VALUES ($1, 1, $2, 'p', 'open', 'offered', 'main', $3)`, other, p.strangerID, p.repo.ID)

	for name, who := range map[string]*http.Cookie{"the owner": p.owner, "the pusher": p.stranger} {
		rr := p.makePrivate("offered", who)
		if rr.Code < 400 || !strings.Contains(rr.Body.String(), service.ErrForkPullOpen.Error()) || p.privateBranches()["offered"] != 0 {
			t.Errorf("%s: %d %s, want %q", name, rr.Code, rr.Body, service.ErrForkPullOpen)
		}
	}
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'closed' WHERE repo_id = $1`, other)
	p.want(p.makePrivate("offered", p.owner), http.StatusOK, "after the pull request closed")
}
