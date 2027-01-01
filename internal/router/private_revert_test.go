package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
