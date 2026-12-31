package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *privateRepo) tip(branch string) string {
	return p.svc.Code.RefHash(context.Background(), service.FullView(p.repo), plumbing.NewBranchReferenceName(branch))
}

func (p *privateRepo) merge(number int, strategy string, publish bool, who *http.Cookie) *httptest.ResponseRecorder {
	p.t.Helper()
	body := map[string]any{"state": "merged", "merge_strategy": strategy}
	if publish {
		body["publish_private"] = true
	}
	return p.send(http.MethodPatch, p.api("/pulls/%d", number), body, who)
}

func (p *privateRepo) audited(action string) int {
	p.t.Helper()
	var n int
	if err := p.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, p.repo.ID).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

func TestPrivateMerge_NeedsAConfirmation(t *testing.T) {
	for strategy, showsCommit := range map[string]bool{"ff": true, "merge": true, "squash": false, "rebase": false} {
		t.Run(strategy, func(t *testing.T) {
			p := newPrivateRepo(t)
			if strategy == "rebase" {
				author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
				if _, err := p.svc.Code.CommitFile(context.Background(), service.FullView(p.repo), "main", "ahead.txt", []byte("x\n"), author, "ahead"); err != nil {
					t.Fatal(err)
				}
			}
			number, before := p.openPull(hiddenBranch, "main", p.invited), p.tip("main")

			rr := p.merge(number, strategy, false, p.invited)
			if p.want(rr, http.StatusConflict, "without the flag"); !strings.Contains(rr.Body.String(), "publish_private") {
				t.Errorf("the refusal doesn't name the flag: %s", rr.Body)
			}
			if p.tip("main") != before || p.pull(number).State != model.PRStateOpen || p.audited("private_branch.merge") != 0 {
				t.Fatal("a refused merge did something")
			}
			p.want(p.merge(number, strategy, true, p.stranger), http.StatusNotFound, "an uninvited writer")

			p.want(p.merge(number, strategy, true, p.invited), http.StatusOK, "with the flag")
			if p.audited("private_branch.merge") != 1 {
				t.Error("the merge isn't in the audit log")
			}
			p.want(p.get(p.path+"/blob/main/"+hiddenMarker+".txt", nil), http.StatusOK, "the merged file for a visitor")
			want := http.StatusNotFound
			if showsCommit {
				want = http.StatusOK
			}
			p.want(p.get(p.path+"/commit/"+p.hidden, nil), want, "the branch's commit for a visitor")
			for _, who := range []*http.Cookie{nil, p.stranger} {
				p.want(p.get(p.path+"/pulls/1", who), http.StatusNotFound, "the merged pull request")
			}
			p.want(p.get(p.path+"/pulls/1", p.invited), http.StatusOK, "the merged pull request for the invited")
		})
	}
}

func TestPrivateMerge_AsksNothing(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("child", hiddenBranch, p.invitedID)
	p.branch("open", "main", p.strangerID)

	p.want(p.merge(p.openPull("open", "main", p.stranger), "merge", false, p.stranger), http.StatusOK, "a visible pull request")
	child := p.openPull("child", hiddenBranch, p.invited)
	page := p.get(fmt.Sprintf("%s/pulls/%d", p.path, child), p.invited)
	p.want(page, http.StatusOK, "the pull request")
	if strings.Contains(page.Body.String(), "This publishes private commits") {
		t.Error("the merge box asks about a merge into a branch of the same list")
	}
	p.want(p.merge(child, "ff", false, p.invited), http.StatusOK, "into a branch on the same list")
}

func TestPrivateMerge_IntoABranchOfAnotherList(t *testing.T) {
	p := newPrivateRepo(t)
	v, err := p.svc.RefAccess.View(context.Background(), p.repo, &p.strangerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.svc.Code.CreateBranch(context.Background(), v.CreatingPrivate(0), "elsewhere", "main"); err != nil {
		t.Fatal(err)
	}
	number := p.openPull(hiddenBranch, "elsewhere", p.owner)
	if page := p.get(p.path+"/pulls/1", p.owner).Body.String(); !strings.Contains(page, "Everyone who can see <span") {
		t.Error("the dialog doesn't say who will see the changes")
	}
	p.want(p.merge(number, "merge", false, p.owner), http.StatusConflict, "without the flag")
	p.want(p.merge(number, "merge", true, p.owner), http.StatusOK, "with the flag")
	p.want(p.get(p.path+"/commit/"+p.hidden, p.stranger), http.StatusOK, "the commit for the other list")
	p.want(p.get(p.path+"/commit/"+p.hidden, nil), http.StatusNotFound, "the commit for a visitor")
}

func TestPrivateMerge_AStackAsksOnce(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("upper", hiddenBranch, p.invitedID)
	bottom, top := p.openPull(hiddenBranch, "main", p.invited), p.openPull("upper", hiddenBranch, p.invited)
	if page := p.get(p.path+"/pulls/2", p.invited).Body.String(); !strings.Contains(page, "The pull requests themselves stay private") {
		t.Error("the merge box doesn't ask for the whole Stack")
	}

	p.want(p.merge(top, "merge", false, p.invited), http.StatusConflict, "without the flag")
	if p.pull(bottom).State != model.PRStateOpen || p.pull(top).State != model.PRStateOpen {
		t.Fatal("a refused merge landed a member")
	}
	p.want(p.merge(top, "merge", true, p.invited), http.StatusOK, "with the flag")
	for _, n := range []int{bottom, top} {
		if pr := p.pull(n); pr.State != model.PRStateMerged || !pr.Private() {
			t.Errorf("#%d is %s, private %v", n, pr.State, pr.Private())
		}
	}
	if n := p.audited("private_branch.merge"); n != 1 {
		t.Errorf("%d audit entries, want one for the list", n)
	}
}

func (p *privateRepo) passes(branch string) {
	p.t.Helper()
	p.want(p.send(http.MethodPost, p.api("/statuses/%s", p.tip(branch)), map[string]any{"state": "success", "context": "ci"}, p.owner), http.StatusCreated, "a status")
}

func (p *privateRepo) waitMerged(number int) bool {
	p.t.Helper()
	for range 500 {
		if p.pull(number).State == model.PRStateMerged {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestPrivateMerge_AutoMergeKeepsTheAnswer(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	arm := map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge"}
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), arm, p.invited), http.StatusConflict, "without the flag")
	if p.pull(number).AutoMergeEnabled {
		t.Fatal("a refused auto-merge is on")
	}
	arm["publish_private"] = true
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), arm, p.invited), http.StatusOK, "with the flag")
	if p.pull(number).AutoMergePublishTo == nil {
		t.Fatal("the answer isn't stored")
	}
	p.passes(hiddenBranch)
	if !p.waitMerged(number) {
		t.Error("the confirmed auto-merge didn't merge")
	}
}

func TestPrivateMerge_AutoMergeArmedBeforeTheBranchWasPrivate(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("fix", "main", p.strangerID)
	number := p.openPull("fix", "main", p.stranger)
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge"}, p.stranger), http.StatusOK, "auto-merge")
	p.want(p.post(p.api("/branches/make-private"), url.Values{"name": {"fix"}}, p.stranger), http.StatusOK, "make private")
	before := p.tip("main")
	p.passes("fix")
	time.Sleep(300 * time.Millisecond)
	if p.pull(number).State != model.PRStateOpen || p.tip("main") != before {
		t.Error("auto-merge published commits nobody agreed to publish")
	}
	if page := p.get(p.path+"/pulls/1", p.stranger).Body.String(); !strings.Contains(page, "It would now publish private commits") {
		t.Error("the merge box doesn't say why auto-merge waits")
	}
}

func TestPrivateMerge_UpdatingAVisibleBranchFromAPrivateBase(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("open", "main", p.invitedID)
	number, before := p.openPull("open", hiddenBranch, p.invited), p.tip("open")
	p.want(p.post(p.api("/pulls/%d/update-branch", number), url.Values{}, p.invited), http.StatusUnprocessableEntity, "update branch")
	if p.tip("open") != before {
		t.Error("the update put private commits on a visible branch")
	}
	p.want(p.get(p.path+"/commit/"+p.hidden, nil), http.StatusNotFound, "the private commit")
}

func TestPrivatePull_Reveal(t *testing.T) {
	p := newPrivateRepo(t)
	_, reader, readerCookie := p.user("r", model.RoleReader)
	p.want(p.send(http.MethodPut, p.api("/invite-lists/%d/members/%s", p.list.ID, reader), nil, p.invited), http.StatusOK, "invite")
	number := p.openPull(hiddenBranch, "main", p.invited)
	reveal := p.api("/pulls/%d/reveal", number)

	p.want(p.send(http.MethodPost, reveal, nil, p.invited), http.StatusUnprocessableEntity, "an open pull request")
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "closed"}, p.invited), http.StatusOK, "close")
	for who, tc := range map[string]struct {
		cookie *http.Cookie
		code   int
		button bool
	}{"a visitor": {nil, http.StatusNotFound, false}, "an uninvited writer": {p.stranger, http.StatusNotFound, false}, "an invited reader": {readerCookie, http.StatusForbidden, false}, "the creator": {p.invited, 0, true}} {
		if shown := strings.Contains(p.get(p.path+"/pulls/1", tc.cookie).Body.String(), "Reveal pull request"); shown != tc.button {
			t.Errorf("%s: the button is shown: %v", who, shown)
		}
		if tc.code != 0 {
			p.want(p.send(http.MethodPost, reveal, nil, tc.cookie), tc.code, who+" reveals")
		}
	}
	req := httptest.NewRequest(http.MethodPost, reveal, nil)
	req.Header.Set("Authorization", "Bearer "+grantOAuthToken(t, p.svc, p.invitedID, model.ScopeRepoRead, model.ScopeRepoWrite))
	p.want(serve(p.h, req), http.StatusForbidden, "an OAuth app reveals")
	p.want(p.get(p.path+"/pulls/1", nil), http.StatusNotFound, "the pull request before")

	p.want(p.send(http.MethodPost, reveal, nil, p.invited), http.StatusOK, "the creator reveals")
	p.want(p.get(p.path+"/pulls/1", nil), http.StatusOK, "the pull request for a visitor")
	p.want(p.get(p.path+"/tree/"+hiddenBranch, nil), http.StatusNotFound, "its branch, which stays private")
	if p.audited("pull.reveal") != 1 {
		t.Error("the reveal isn't in the audit log")
	}
}

func TestPrivateBranch_APullRequestDoesNotClaimSomebodyElsesBranch(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("theirs", "main", p.strangerID)
	p.branch("mine", "main", p.invitedID)
	p.openPull("theirs", "main", p.invited)
	make := func(name string) *httptest.ResponseRecorder {
		return p.post(p.api("/branches/make-private"), url.Values{"name": {name}}, p.invited)
	}
	p.want(make("theirs"), http.StatusForbidden, "a branch the author of its pull request never pushed")

	testutil.Exec(t, p.db, `UPDATE pull_requests SET base_branch = 'mine' WHERE repo_id = $1`, p.repo.ID)
	p.want(make("mine"), http.StatusOK, "their own branch")
	if live := p.privateBranches(); live["theirs"] != 0 || live["mine"] == 0 {
		t.Errorf("private branches: %v", live)
	}
	p.want(p.get(p.path+"/tree/theirs", p.stranger), http.StatusOK, "the other person's branch")
	if slices.Contains(p.readList(p.privateBranches()["mine"], p.invited).names(), "theirs") {
		t.Error("the list took the other branch")
	}
}

func TestPrivateBranch_ProvesNothingWithoutAPush(t *testing.T) {
	p := newPrivateRepo(t)
	p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, p.invited), http.StatusOK, "make visible")
	p.openPull(hiddenBranch, "main", p.stranger)
	p.want(p.post(p.api("/branches/make-private"), url.Values{"name": {hiddenBranch}}, p.stranger), http.StatusForbidden, "somebody else's branch, whose pushes were private")
}

func TestPrivateMerge_AnAppCannotAgree(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	token := grantOAuthToken(t, p.svc, p.invitedID, model.ScopeRepoRead, model.ScopeRepoWrite)
	for _, body := range []string{`{"state":"merged","merge_strategy":"merge","publish_private":true}`, `{"auto_merge":"enable","auto_merge_strategy":"merge","publish_private":true}`} {
		req := httptest.NewRequest(http.MethodPatch, p.api("/pulls/%d", number), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		p.want(serve(p.h, req), http.StatusForbidden, body)
	}
	if pr := p.pull(number); pr.State != model.PRStateOpen || pr.AutoMergeEnabled {
		t.Error("an app published private commits")
	}
}

func TestPrivateMerge_TheAnswerEndsWhenMorePeopleSeeTheBase(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("base", "main", p.strangerID)
	p.want(p.post(p.api("/branches/make-private"), url.Values{"name": {"base"}}, p.stranger), http.StatusOK, "make private")
	list := p.privateBranches()["base"]
	testutil.Exec(t, p.db, `INSERT INTO invite_list_members (list_id, user_id) VALUES ($1, $2)`, list, p.invitedID)
	number := p.openPull(hiddenBranch, "base", p.invited)
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge", "publish_private": true}, p.invited), http.StatusOK, "arm")
	if p.pull(number).AutoMergePublishTo == nil {
		t.Fatal("the answer isn't stored")
	}
	p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", list), nil, p.stranger), http.StatusOK, "make the base visible")
	if p.pull(number).AutoMergePublishTo != nil {
		t.Error("the answer for the invited people now counts for everybody")
	}
}

func TestPrivateMerge_TheAnswerIsForOneAudience(t *testing.T) {
	arm := map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge", "publish_private": true}
	private := func(p *privateRepo, name string) int64 {
		t.Helper()
		p.branch(name, "main", p.strangerID)
		p.want(p.post(p.api("/branches/make-private"), url.Values{"name": {name}}, p.stranger), http.StatusOK, "make private")
		list := p.privateBranches()[name]
		testutil.Exec(t, p.db, `INSERT INTO invite_list_members (list_id, user_id) VALUES ($1, $2)`, list, p.invitedID)
		return list
	}
	stays := func(p *privateRepo, number int) {
		t.Helper()
		p.passes(p.pull(number).HeadBranch)
		time.Sleep(300 * time.Millisecond)
		if p.pull(number).State != model.PRStateOpen {
			t.Error("the answer for the invited people published the commits to everybody")
		}
	}

	t.Run("the base of the stack becomes visible", func(t *testing.T) {
		p := newPrivateRepo(t)
		list := private(p, "base")
		below := p.openPull(hiddenBranch, "base", p.invited)
		p.branch("above", hiddenBranch, p.invitedID)
		number := p.openPull("above", hiddenBranch, p.invited)
		if p.pull(number).StackID == nil {
			t.Fatal("no stack")
		}
		p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), arm, p.invited), http.StatusOK, "arm")
		if to := p.pull(number).AutoMergePublishTo; to == nil || *to != list {
			t.Fatalf("answer for %v, want list %d", to, list)
		}
		p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", list), nil, p.stranger), http.StatusOK, "make visible")
		p.passes(p.pull(below).HeadBranch)
		stays(p, number)
	})
	t.Run("the base is deleted and made again", func(t *testing.T) {
		p := newPrivateRepo(t)
		private(p, "base")
		number := p.openPull(hiddenBranch, "base", p.invited)
		p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), arm, p.invited), http.StatusOK, "arm")
		if _, err := p.svc.Code.DeleteBranch(context.Background(), service.FullView(p.repo), "base"); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, p.db, `DELETE FROM private_branches WHERE repo_id = $1 AND name = 'base'`, p.repo.ID)
		p.branch("base", "main", p.strangerID)
		stays(p, number)
	})
}

func TestPrivateMerge_RestackingAVisibleBranchOntoAPrivateOne(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("open", "main", p.invitedID)
	p.openPull(hiddenBranch, "main", p.invited)
	number, before := p.openPull("open", hiddenBranch, p.invited), p.tip("open")
	if p.pull(number).StackID == nil {
		t.Fatal("the pull request joined no Stack")
	}
	p.want(p.send(http.MethodPost, p.api("/pulls/%d/restack", number), nil, p.invited), http.StatusUnprocessableEntity, "restack")
	if p.tip("open") != before {
		t.Error("the restack put private commits on a visible branch")
	}
}
