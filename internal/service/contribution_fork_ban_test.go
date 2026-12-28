package service_test

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newForkBanEnv(t *testing.T) *forkCIEnv {
	t.Helper()
	e := newForkCIEnv(t)
	t.Cleanup(func() { _ = concurrency.Wait(testCtx) })
	e.waitForRuns(1)
	return e
}

func (e *forkCIEnv) stored() *model.PullRequest {
	e.t.Helper()
	pr, err := store.NewPullStore(e.db).GetByID(testCtx, e.pull.ID)
	e.must(err)
	return pr
}

func (e *forkCIEnv) pushed(by ciUser, action packp.Action) string {
	e.t.Helper()
	name := plumbing.NewBranchReferenceName("fix-x")
	old, err := e.git(e.fork).Reference(name, true)
	e.must(err)
	cmd := &packp.Command{Name: name, Old: old.Hash()}
	if action == packp.Delete {
		e.must(e.git(e.fork).Storer.RemoveReference(name))
	} else {
		cmd.New = e.commit(e.fork, "fix-x", map[string]string{"n.txt": time.Now().String()})
	}
	e.svcs.Push.AfterPush(e.fork, e.git(e.fork), service.CloseActor{UserID: by.id, Username: by.name}, []*packp.Command{cmd}, nil, nil)
	e.must(concurrency.Wait(testCtx))
	return cmd.New.String()
}

func (e *forkCIEnv) unban(who ciUser) {
	e.t.Helper()
	e.must(e.svcs.Contribution.Unban(testCtx, e.repo, e.owner.id, e.owner.name, who.id))
	e.must(concurrency.Wait(testCtx))
}

func TestBan_ReopeningBringsInNoPushOfABannedFriend(t *testing.T) {
	e := newForkBanEnv(t)
	friend := e.role(e.fork, model.RoleWriter)
	e.mustBan(friend)
	e.pushed(friend, packp.Update)
	for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
		pr, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, state, e.owner.id)
		e.must(err)
		if pr.HeadSHA != e.forkSHA.String() {
			t.Errorf("%s: the head moved to %s", state, pr.HeadSHA)
		}
	}
}

func TestBan_DeletingTheForksBranchClosesNothingUntilTheBanIsLifted(t *testing.T) {
	for _, who := range []string{"author", "friend"} {
		t.Run(who, func(t *testing.T) {
			e := newForkBanEnv(t)
			banned := e.forker
			if who == "friend" {
				banned = e.role(e.fork, model.RoleWriter)
			}
			e.mustBan(banned)
			e.pushed(banned, packp.Delete)
			if got := e.stored().State; got != model.PRStateOpen {
				t.Errorf("after the deletion the pull request is %s", got)
			}
			e.unban(banned)
			if got := e.stored().State; got != model.PRStateClosed {
				t.Errorf("after the ban the pull request is %s", got)
			}
		})
	}
}

func TestBan_APushWithoutAPersonMovesNothingABannedFriendCouldHavePushed(t *testing.T) {
	for _, name := range []string{"deploy key", "workflow"} {
		t.Run(name, func(t *testing.T) {
			e := newForkBanEnv(t)
			var by ciUser
			if name == "workflow" {
				bot, err := store.NewUserStore(e.db).ActionsBot(testCtx)
				e.must(err)
				by = ciUser{id: bot.ID, name: bot.Username}
			}
			e.mustBan(e.user())
			before := e.pushed(by, packp.Update)
			if got := e.stored().HeadSHA; got != before {
				t.Fatalf("a ban on somebody without access to the fork holds the head at %s, want %s", got, before)
			}

			friend := e.role(e.fork, model.RoleWriter)
			e.mustBan(friend)
			e.pushed(by, packp.Update)
			if got := e.stored().HeadSHA; got != before {
				t.Errorf("the head moved to %s", got)
			}
			e.pushed(by, packp.Delete)
			if got := e.stored().State; got != model.PRStateOpen {
				t.Errorf("after the deletion the pull request is %s", got)
			}
			e.unban(friend)
			if got := e.stored().State; got != model.PRStateClosed {
				t.Errorf("after the ban the pull request is %s", got)
			}
		})
	}
}

func TestBan_DeletingTheForkClosesNothingUntilTheBanIsLifted(t *testing.T) {
	e := newForkBanEnv(t)
	e.mustBan(e.forker)
	e.must(e.svcs.Repo.Delete(testCtx, e.fork.ID, e.forker.id))
	if got := e.stored().State; got != model.PRStateOpen {
		t.Errorf("after the deletion the pull request is %s", got)
	}
	e.unban(e.forker)
	if got := e.stored().State; got != model.PRStateClosed {
		t.Errorf("after the ban the pull request is %s", got)
	}
}

func TestBan_ATransferToTheBannedAuthorCatchesUpTheirPull(t *testing.T) {
	e := newForkBanEnv(t)
	e.exec(`UPDATE repositories SET name = name || '-fork' WHERE id = $1`, e.fork.ID)
	e.mustBan(e.forker)
	transfer, err := e.svcs.Repo.TransferRepo(testCtx, e.repo, e.owner.id, e.forker.name)
	e.must(err)
	old, err := service.RepoDir(e.root, e.fork.OwnerName, e.fork.Name+".git")
	e.must(err)
	fork, err := store.NewRepoStore(e.db).GetByID(testCtx, e.fork.ID)
	e.must(err)
	moved, err := service.RepoDir(e.root, fork.OwnerName, fork.Name+".git")
	e.must(err)
	e.must(os.Rename(old, moved))
	e.fork = fork
	want := e.pushed(e.forker, packp.Update)
	if got := e.stored().HeadSHA; got == want {
		t.Fatal("the head moved during the ban")
	}

	_, err = e.svcs.Repo.AcceptTransfer(testCtx, transfer.ID, e.forker.id, e.repo.OwnerName+"/"+e.repo.Name)
	e.must(err)
	e.must(concurrency.Wait(testCtx))
	if got := e.stored().HeadSHA; got != want {
		t.Errorf("head after the transfer = %s, want %s", got, want)
	}
}

func TestBan_DoesNothingToWhoBecameAnOwner(t *testing.T) {
	e := newForkBanEnv(t)
	e.mustBan(e.forker)
	org, err := e.svcs.Org.Create(testCtx, e.owner.id, "org-"+testutil.UniqueSuffix(t), "", "")
	e.must(err)
	t.Cleanup(func() {
		e.exec(`UPDATE repositories SET org_id = NULL, owner_id = $2, owner_name = $3 WHERE id = $1`, e.repo.ID, e.owner.id, e.owner.name)
	})
	_, err = e.svcs.Repo.TransferRepo(testCtx, e.repo, e.owner.id, org.Name)
	e.must(err)
	e.exec(`INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, org.ID, e.forker.id)
	if banned, err := e.svcs.Contribution.Banned(testCtx, e.repo.ID, e.forker.id); err != nil || banned {
		t.Errorf("an owner counts as banned: %v %v", banned, err)
	}
	if want, got := e.pushed(e.forker, packp.Update), e.stored().HeadSHA; got != want {
		t.Errorf("the owner's pull request stands at %s, want %s", got, want)
	}
}

func TestBan_ABannedReviewerIsAskedNothing(t *testing.T) {
	e := newGateEnv(t)
	reviewer, other := e.role(e.repo, model.RoleReader), e.role(e.repo, model.RoleReader)
	e.environment("production", model.CIEnvironmentRules{}, reviewer.name, other.name)
	e.mustBan(reviewer)
	var env int64
	e.must(e.db.QueryRow(`SELECT id FROM ci_environments WHERE repo_id = $1`, e.repo.ID).Scan(&env))
	ids, err := store.NewCIEnvironmentStore(e.db).ReviewerIDs(testCtx, env)
	e.must(err)
	if !slices.Equal(ids, []int64{other.id}) {
		t.Errorf("reviewers = %v, want %d alone", ids, other.id)
	}
}

func TestBan_HoldsInAnOrganizationsRepository(t *testing.T) {
	e := newForkBanEnv(t)
	org, err := e.svcs.Org.Create(testCtx, e.owner.id, "org-"+testutil.UniqueSuffix(t), "", "")
	e.must(err)
	_, err = e.svcs.Repo.TransferRepo(testCtx, e.repo, e.owner.id, org.Name)
	e.must(err)
	e.repo, err = store.NewRepoStore(e.db).GetByID(testCtx, e.repo.ID)
	e.must(err)
	var env int64
	e.must(e.db.QueryRow(`INSERT INTO ci_environments (repo_id, name, require_review) VALUES ($1, 'production', TRUE) RETURNING id`, e.repo.ID).Scan(&env))
	e.exec(`INSERT INTO ci_environment_reviewers (environment_id, user_id) VALUES ($1, $2)`, env, e.forker.id)
	e.mustBan(e.forker)

	for _, action := range model.ContributionActions {
		if err := e.svcs.Contribution.Check(testCtx, e.repo, e.forker.id, action); !errors.Is(err, service.ErrBanned) {
			t.Errorf("%s: %v", action, err)
		}
	}
	if err := e.svcs.Contribution.CheckBan(testCtx, e.repo, e.forker.id); !errors.Is(err, service.ErrBanned) {
		t.Errorf("editing: %v", err)
	}
	if ids, err := store.NewCIEnvironmentStore(e.db).ReviewerIDs(testCtx, env); err != nil || len(ids) != 0 {
		t.Errorf("reviewers = %v %v", ids, err)
	}
	e.pushed(e.forker, packp.Update)
	if got := e.stored().HeadSHA; got != e.forkSHA.String() {
		t.Errorf("the head moved to %s", got)
	}
	e.pushed(e.forker, packp.Delete)
	if got := e.stored().State; got != model.PRStateOpen {
		t.Errorf("after the deletion the pull request is %s", got)
	}
}
