package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type changePull struct {
	Number      int
	Title, Body string
	HeadBranch  string `json:"head_branch"`
}

func (p *privateRepo) opened(what string, rr *httptest.ResponseRecorder) changePull {
	p.t.Helper()
	var out changePull
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
		p.t.Fatalf("%s: %d %s", what, rr.Code, rr.Body)
	}
	return out
}

func TestPrivatePick_ItsPullRequestIsForTheSamePeople(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	p.listen()
	pick := p.api("/commits/%s/cherry-pick", p.hidden)
	var pr changePull
	p.silent("a pick of a private commit", func() {
		pr = p.opened("pick", p.send(http.MethodPost, pick, map[string]any{"base_branch": "main"}, p.invited))
	})
	if p.privateBranches()[pr.HeadBranch] != p.list.ID {
		t.Errorf("branch %s isn't on the commit's list", pr.HeadBranch)
	}
	page := fmt.Sprintf("%s/pulls/%d", p.path, pr.Number)
	p.want(p.get(page, p.invited), http.StatusOK, "the invited person")
	p.want(p.get(page, p.stranger), http.StatusNotFound, "another writer")

	rr := p.send(http.MethodPost, pick, map[string]any{"base_branch": "main", "branch": pr.HeadBranch}, p.stranger)
	absent := p.send(http.MethodPost, p.api("/commits/%s/cherry-pick", strings.Repeat("1", 40)), map[string]any{"base_branch": "main", "branch": pr.HeadBranch}, p.stranger)
	if rr.Code != http.StatusNotFound || rr.Body.String() != absent.Body.String() {
		t.Errorf("another writer's pick = %d %s, of a missing commit %d %s", rr.Code, rr.Body, absent.Code, absent.Body)
	}
}

func TestPrivateRevert_OfAHiddenPullRequestDoesNotNameIt(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	p.want(p.merge(number, "squash", true, p.invited), http.StatusOK, "merge")
	p.want(p.send(http.MethodPost, p.api("/pulls/%d/revert", number), map[string]any{}, p.stranger), http.StatusNotFound, "another writer")

	pr := p.opened("revert", p.send(http.MethodPost, p.api("/pulls/%d/revert", number), map[string]any{}, p.invited))
	merged := p.tip("main")
	if pr.Body != "Reverts commit "+merged || pr.HeadBranch != "revert-"+merged[:7] {
		t.Errorf("the public pull request names more than the commit on main: %+v", pr)
	}
	p.want(p.get(fmt.Sprintf("%s/pulls/%d", p.path, pr.Number), p.stranger), http.StatusOK, "another writer reads the revert")
}

func TestPrivatePull_ARevertedEventIsForPeopleWhoSeeTheNewPullRequest(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	p.branch("open", "main", p.strangerID)
	visible, hidden := p.openPull("open", "main", p.stranger), p.openPull(hiddenBranch, "main", p.invited)
	testutil.Exec(t, p.db, `INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type, detail) VALUES ($1, $2, 'x', 'reverted', $3)`, p.pull(visible).ID, p.invitedID, fmt.Sprint(hidden))
	page := fmt.Sprintf("%s/pulls/%d", p.path, visible)
	for name, tc := range map[string]struct {
		who   *http.Cookie
		shown bool
	}{"invited": {p.invited, true}, "another writer": {p.stranger, false}, "signed out": {nil, false}} {
		if body := p.get(page, tc.who).Body.String(); strings.Contains(body, "to revert this") != tc.shown {
			t.Errorf("%s: event shown = %t", name, !tc.shown)
		}
	}
}

func TestPrivateRevert_AfterTheBaseIsMadeVisible(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	p.branch("topic", hiddenBranch, p.invitedID)
	number := p.openPull("topic", hiddenBranch, p.invited)
	p.want(p.merge(number, "squash", false, p.invited), http.StatusOK, "merge")
	dialog := fmt.Sprintf("/fragments%s/pulls/%d/revert", p.path, number)
	if body := p.get(dialog, p.invited).Body.String(); !strings.Contains(body, "is private.") || !strings.Contains(body, fmt.Sprintf(`value="revert-pull-%d"`, number)) {
		t.Errorf("on a private base: %s", body)
	}

	p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, p.invited), http.StatusOK, "make visible")
	if body := p.get(dialog, p.invited).Body.String(); strings.Contains(body, "is private.") || strings.Contains(body, "revert-pull-") {
		t.Errorf("on a base everybody sees: %s", body)
	}
	pr := p.opened("revert", p.send(http.MethodPost, p.api("/pulls/%d/revert", number), map[string]any{}, p.invited))
	if merged := p.tip(hiddenBranch); pr.Body != "Reverts commit "+merged || pr.HeadBranch != "revert-"+merged[:7] {
		t.Errorf("the public pull request names the hidden one: %+v", pr)
	}
}

func TestPrivateRevert_AfterTheCommitsOfThePrivateBaseArePublic(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	p.branch("topic", hiddenBranch, p.invitedID)
	number := p.openPull("topic", hiddenBranch, p.invited)
	p.want(p.merge(number, "ff", false, p.invited), http.StatusOK, "merge")
	outer := p.openPull(hiddenBranch, "main", p.invited)
	p.want(p.merge(outer, "ff", true, p.invited), http.StatusOK, "publish")
	if p.privateBranches()[hiddenBranch] == 0 {
		t.Fatal("the branch is gone")
	}
	pr := p.opened("revert", p.send(http.MethodPost, p.api("/pulls/%d/revert", number), map[string]any{}, p.invited))
	if p.privateBranches()[pr.HeadBranch] != 0 {
		t.Fatal("the revert's branch is private, so this test shows nothing")
	}
	commit := p.get(p.path+"/commit/"+p.tip(pr.HeadBranch), p.stranger).Body.String()
	if strings.Contains(commit, "PR of topic") || strings.Contains(commit, "pull request #") || strings.Contains(pr.HeadBranch, "pull") {
		t.Errorf("%s names the hidden pull request: %s", pr.HeadBranch, commit)
	}
}

func TestPrivatePick_OfAMergeCommitThatLeftThePublicBranch(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	before := p.tip("main")
	number := p.openPull(hiddenBranch, "main", p.invited)
	p.want(p.merge(number, "squash", true, p.invited), http.StatusOK, "merge")
	merged := p.tip("main")
	git, err := gogit.PlainOpen(p.gitDir(p.repo))
	if err != nil {
		t.Fatal(err)
	}
	if err := git.Storer.SetReference(plumbing.NewHashReference("refs/heads/main", plumbing.NewHash(before))); err != nil {
		t.Fatal(err)
	}
	p.want(p.get(p.path+"/commit/"+merged, p.invited), http.StatusOK, "the invited person reads it")
	p.want(p.get(p.path+"/commit/"+merged, p.stranger), http.StatusNotFound, "another writer reads it")
	p.want(p.post(p.api("/branches"), url.Values{"name": {"others"}, "private": {"true"}}, p.owner), http.StatusCreated, "a branch on a second list")
	for target, who := range map[string]*http.Cookie{"main": p.invited, "others": p.owner} {
		rr := p.send(http.MethodPost, p.api("/commits/%s/cherry-pick", merged), map[string]any{"base_branch": target, "branch": "copy"}, who)
		if rr.Code != http.StatusUnprocessableEntity || p.tip("copy") != "" {
			t.Errorf("onto %s = %d %s", target, rr.Code, rr.Body)
		}
	}
	pr := p.opened("onto its own list", p.send(http.MethodPost, p.api("/commits/%s/cherry-pick", p.hidden), map[string]any{"base_branch": "main"}, p.invited))
	if p.privateBranches()[pr.HeadBranch] != p.list.ID {
		t.Error("a pick for the people who see the commit isn't on their list")
	}
}
