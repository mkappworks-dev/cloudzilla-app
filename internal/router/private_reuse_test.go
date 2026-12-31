package router_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const oldPrivate = "old-private"

// deletedPrivate is a hidden pull request, and a hidden Run, whose private branch is gone, so its name is free.
func deletedPrivate(t *testing.T) (p *privateRepo, invited, stranger *gitClone, number int, sha string) {
	p, invited, stranger = newPushedRepo(t)
	sha = invited.commit(oldPrivate, "origin/main", "quiet.txt")
	invited.git("push", "-q", "-o", "private", "origin", oldPrivate)
	number = p.openPull(oldPrivate, "main", p.invited)
	testutil.Exec(t, p.db, `INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, status, list_id)
		VALUES ($1, 77, 'ci.yml', 'ci', '', 'push', $2, $3, 'success', $4)`, p.repo.ID, "refs/heads/"+oldPrivate, sha, p.privateBranches()[oldPrivate])
	return p, invited, stranger, number, sha
}

func (p *privateRepo) deleteBranch(name string) {
	p.t.Helper()
	if _, err := p.svc.Code.DeleteBranch(context.Background(), service.FullView(p.repo), name); err != nil {
		p.t.Fatal(err)
	}
}

func (p *privateRepo) stillHidden(number int, sha string) {
	p.t.Helper()
	for path, want := range map[string]int{fmt.Sprintf("%s/pulls/%d", p.path, number): 200, p.path + "/commit/" + sha: 200, p.path + "/actions/runs/77": 200} {
		if got := p.get(path, p.stranger).Code; got != http.StatusNotFound {
			p.t.Errorf("%s: %d for the person who took the name", path, got)
		}
		if got := p.get(path, p.invited).Code; got != want {
			p.t.Errorf("%s: %d for the person who was invited", path, got)
		}
	}
}

func TestPrivateReuse_ANewPrivateBranchDoesNotTakeTheOpenPull(t *testing.T) {
	p, invited, stranger, number, sha := deletedPrivate(t)
	was := p.privateBranches()[oldPrivate]
	p.deleteBranch(oldPrivate)

	stranger.commit("mine", "origin/main", "mine.txt")
	stranger.refused("push", "-o", "private", "origin", "mine:"+oldPrivate)
	p.want(p.post(p.api("/branches"), url.Values{"name": {oldPrivate}, "private": {"true"}}, p.stranger), http.StatusUnprocessableEntity, "create")
	p.stillHidden(number, sha)

	// Others on the list would see new commits, so nobody joins it unasked, an administrator included.
	invited.commit("again", "origin/main", "again.txt")
	if out, err := invited.run(invited.dir, "push", "-o", "private", "origin", "again:"+oldPrivate); err == nil || !strings.Contains(out, service.ErrNameHasPrivatePull.Error()) {
		t.Errorf("push: %v\n%s", err, out)
	}
	rr := p.post(p.api("/branches"), url.Values{"name": {oldPrivate}, "private": {"true"}}, p.owner)
	p.want(rr, http.StatusUnprocessableEntity, "create by an administrator")
	if !strings.Contains(rr.Body.String(), service.ErrNameHasPrivatePull.Error()) {
		t.Errorf("create by an administrator: %s", rr.Body)
	}

	invited.git("push", "-q", "origin", oldPrivate)
	if now := p.privateBranches()[oldPrivate]; now != was {
		t.Errorf("the branch came back on list %d, want %d", now, was)
	}
}

func TestPrivateReuse_MakePrivateDoesNotTakeThePulls(t *testing.T) {
	testutil.Parallel(t)
	for _, state := range []string{"open", "closed"} {
		t.Run(state, func(t *testing.T) {
			p, _, stranger, number, sha := deletedPrivate(t)
			if state == "closed" {
				p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "closed"}, p.invited), http.StatusOK, "close")
			}
			p.deleteBranch(oldPrivate)
			stranger.commit("mine", "origin/main", "mine.txt")
			stranger.git("push", "-q", "origin", "mine:"+oldPrivate)
			p.eventually("the push event", func() bool {
				return p.scan(`SELECT COUNT(*) FROM events WHERE repo_id = $1 AND event_type = 'push' AND payload->>'branch' = $2`, p.repo.ID, oldPrivate) > 0
			})
			want := http.StatusUnprocessableEntity
			if state == "closed" {
				want = http.StatusOK
			}
			p.want(p.send(http.MethodPost, p.api("/branches/make-private?name="+oldPrivate), nil, p.stranger), want, "make private")
			p.stillHidden(number, sha)
			p.want(p.send(http.MethodPost, p.api("/pulls/%d/reveal", number), nil, p.stranger), http.StatusNotFound, "reveal")
			if state == "closed" {
				p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "open"}, p.invited), http.StatusConflict, "reopen")
				p.stillHidden(number, sha)
			}
		})
	}
}

func TestPrivateBranch_ARefusedCreateLeavesTheVisiblePullVisible(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("topic", "main", p.strangerID)
	number := p.openPull("topic", "main", p.stranger)
	p.deleteBranch("topic")
	refs, err := p.svc.RefAccess.View(context.Background(), p.repo, &p.repo.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	hidden := 0
	refuse := func(*gogit.Repository, plumbing.Hash, plumbing.Hash) error {
		hidden = p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), p.stranger).Code
		return errors.New("refused")
	}
	if err := p.svc.Code.CreateBranch(context.Background(), refs.CreatingPrivate(0), "topic", "main", refuse); err == nil {
		t.Fatal("created")
	}
	if hidden != http.StatusNotFound {
		t.Errorf("while the branch was being made: %d", hidden)
	}
	if rr := p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), nil); rr.Code != http.StatusOK {
		t.Errorf("after the refusal: %d", rr.Code)
	}
}

func TestPrivateMerge_TheBaseStillTakesPushes(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	push := func(args ...string) {
		t.Helper()
		invited.git(append([]string{"push", "-q"}, args...)...)
	}
	invited.commit("base-b", "origin/main", "b.txt")
	push("-o", "private", "origin", "base-b")
	other := invited.commit("from-a", "origin/main", "a.txt")
	push("-o", "private", "origin", "from-a")
	p.want(p.merge(p.openPull("from-a", "base-b", p.invited), "merge", true, p.invited), http.StatusOK, "merge")

	invited.git("fetch", "-q")
	invited.commit("base-b", "origin/base-b", "b2.txt")
	push("origin", "base-b")
	invited.commit("on-top", "base-b", "top.txt")
	push("origin", "on-top")
	live := p.privateBranches()
	if live["on-top"] != live["base-b"] || live["from-a"] == live["base-b"] {
		t.Errorf("lists = %v", live)
	}

	// What the other list got since isn't on this one.
	invited.commit("from-a", other, "a2.txt")
	push("origin", "from-a")
	invited.git("checkout", "-q", "base-b")
	invited.git("merge", "-q", "-m", "take more", "from-a")
	invited.refused("push", "origin", "base-b")
}

func TestPrivateMerge_ABranchOnTwoListsNeedsAPullToSayWhose(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	for _, name := range []string{"base-b", "from-a"} {
		invited.commit(name, "origin/main", name+".txt")
		invited.git("push", "-q", "-o", "private", "origin", name)
	}
	lists := p.privateBranches()
	p.want(p.merge(p.openPull("from-a", "base-b", p.invited), "merge", true, p.invited), http.StatusOK, "merge")
	invited.refused("push", "origin", "from-a:either")

	p.openPull("from-a", "main", p.invited)
	p.deleteBranch("from-a")
	invited.git("push", "-q", "origin", "from-a")
	if now := p.privateBranches()["from-a"]; now != lists["from-a"] {
		t.Errorf("restored on list %d, want %d", now, lists["from-a"])
	}
}

func TestPrivateMerge_AStackBoundaryShowsNothing(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	invited.commit("base-b", "origin/main", "b.txt")
	invited.git("push", "-q", "-o", "private", "origin", "base-b")
	invited.commit("member", "base-b", "member.txt")
	invited.git("push", "-q", "origin", "member")
	member := p.openPull("member", "base-b", p.invited)
	secret := invited.commit("from-a", "origin/main", "a.txt")
	invited.git("push", "-q", "-o", "private", "origin", "from-a")
	number := p.openPull("from-a", "base-b", p.invited)

	// A restack that conflicts records where the member should start, which its people may not see yet.
	testutil.Exec(t, p.db, `UPDATE pull_requests SET stack_base_sha = $3, state = 'closed' WHERE repo_id = $1 AND number = $2`, p.repo.ID, member, secret)

	invited.git("checkout", "-q", "base-b")
	invited.git("merge", "-q", "-m", "take", "from-a")
	invited.refused("push", "origin", "base-b")
	if rr := p.merge(number, "merge", false, p.invited); rr.Code == http.StatusOK {
		t.Error("merged without asking")
	}
	p.want(p.merge(number, "merge", true, p.invited), http.StatusOK, "confirmed merge")
}
