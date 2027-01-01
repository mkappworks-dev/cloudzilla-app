package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *privateRepo) send(method, path string, body any, who *http.Cookie) *httptest.ResponseRecorder {
	p.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		p.t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", testCSRF)
	cookies := []*http.Cookie{{Name: "csrf_token", Value: testCSRF}}
	if who != nil {
		cookies = append(cookies, who)
	}
	return serve(p.h, req, cookies...)
}

func (p *privateRepo) branch(name, from string, who int64) {
	p.t.Helper()
	v, err := p.svc.RefAccess.View(context.Background(), p.repo, &who)
	if err != nil {
		p.t.Fatal(err)
	}
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	upd, err := p.svc.Code.CommitFileOnNewBranch(context.Background(), v, from, name, name+".txt", []byte(name+"\n"), author, name)
	if err != nil {
		p.t.Fatalf("branch %s: %v", name, err)
	}
	if err := store.NewInviteListStore(p.db).BranchMoved(context.Background(), p.repo.ID, who, name, "", upd.New.String()); err != nil {
		p.t.Fatal(err)
	}
	if !p.svc.InviteList.IsPrivate(context.Background(), p.repo, name) {
		p.svc.Event.RecordPush(context.Background(), who, "x", &p.repo.ID, p.repo.Name, p.repo.OwnerName, model.PushSummary{Branch: name})
	}
}

func (p *privateRepo) openPull(head, base string, who *http.Cookie) int {
	p.t.Helper()
	rr := p.send(http.MethodPost, "/api/v1/repos"+p.path+"/pulls", map[string]any{"title": "PR of " + head, "body": hiddenMarker, "head_branch": head, "base_branch": base}, who)
	var pr struct{ Number int }
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &pr) != nil {
		p.t.Fatalf("open %s: %d %s", head, rr.Code, rr.Body)
	}
	return pr.Number
}

func (p *privateRepo) pull(number int) *model.PullRequest {
	p.t.Helper()
	pr, err := store.NewPullStore(p.db).GetByNumber(context.Background(), p.repo.ID, number)
	if err != nil {
		p.t.Fatal(err)
	}
	return pr
}

func TestPrivatePull_EveryRouteAnswersAsForAnUnusedNumber(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	const absent = 9
	before := *p.pull(number)

	at := func(pattern string, n int) string {
		path := strings.NewReplacer("{owner}/{repo}", strings.TrimPrefix(p.path, "/"), "{number}", strconv.Itoa(n), "/*", "").Replace(pattern)
		for _, param := range []string{"{id}", "{commentID}", "{reviewID}", "{labelID}", "{issueNumber}"} {
			path = strings.ReplaceAll(path, param, "1")
		}
		if strings.Contains(path, "{") {
			t.Fatalf("%s: a parameter this test doesn't fill", path)
		}
		return path
	}
	bodies := []any{map[string]any{}, map[string]any{"state": "merged"}, map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge"}, map[string]any{"title": "x"}}
	routes := 0
	err := chi.Walk(p.h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.Contains(pattern, "/pulls/{number}") {
			return nil
		}
		routes++
		for who, cookie := range map[string]*http.Cookie{"signed out": nil, "uninvited writer": p.stranger} {
			for _, body := range bodies {
				hidden, unused := p.send(method, at(pattern, number), body, cookie), p.send(method, at(pattern, absent), body, cookie)
				got := answer(hidden, fmt.Sprintf("/pulls/%d", number), fmt.Sprintf("%%2Fpulls%%2F%d", number))
				want := answer(unused, fmt.Sprintf("/pulls/%d", absent), fmt.Sprintf("%%2Fpulls%%2F%d", absent))
				if got != want || hidden.Code < 300 {
					t.Errorf("%s %s as %s: %d, an unused number %d\n%s", method, pattern, who, hidden.Code, unused.Code, firstDifference(got, want))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if routes < 40 {
		t.Errorf("only %d routes with a pull request number were found", routes)
	}
	if after := *p.pull(number); after.UpdatedAt != before.UpdatedAt || after.State != before.State {
		t.Error("a refused request changed the pull request")
	}
	for _, tab := range []string{"", "/conversation", "/commits", "/checks", "/files"} {
		for who, cookie := range map[string]*http.Cookie{"invited": p.invited, "owner": p.owner} {
			if rr := p.get(fmt.Sprintf("%s/pulls/%d%s", p.path, number, tab), cookie); rr.Code != http.StatusOK {
				t.Errorf("tab %q as %s: %d", tab, who, rr.Code)
			}
		}
	}
}

func TestPrivatePull_ItsCommentsCannotBeReachedByID(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	if rr := p.post(fmt.Sprintf("/api/v1/repos%s/pulls/%d/comments", p.path, number), url.Values{"body": {hiddenMarker}}, p.invited); rr.Code >= 400 {
		t.Fatalf("comment: %d %s", rr.Code, rr.Body)
	}
	var id int64
	if err := p.db.QueryRow(`SELECT id FROM comments WHERE pull_id = $1`, p.pull(number).ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := func(id int64) string { return fmt.Sprintf("/api/v1/repos%s/comments/%d/reactions", p.path, id) }
	for who, cookie := range map[string]*http.Cookie{"signed out": nil, "uninvited writer": p.stranger} {
		if got, want := p.get(path(id), cookie), p.get(path(1<<40), cookie); got.Code != http.StatusNotFound || answer(got) != answer(want) {
			t.Errorf("reactions as %s: %d %s", who, got.Code, got.Body)
		}
	}
	form := url.Values{"emoji": {"heart"}}
	if rr := p.post(path(id), form, p.stranger); rr.Code != http.StatusNotFound {
		t.Errorf("reacting as an uninvited writer: %d", rr.Code)
	}
	if rr := p.post(path(id), form, p.invited); rr.Code != http.StatusOK {
		t.Errorf("reacting as an invited one: %d %s", rr.Code, rr.Body)
	}
}

func TestPrivatePull_OpeningFromWhatTheAuthorCannotSee(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	if pr := p.pull(number); pr.Lists.Head == nil || *pr.Lists.Head != p.list.ID || pr.Lists.Base != nil {
		t.Fatalf("lists = %+v, want the head on %d", pr.Lists, p.list.ID)
	}
	p.branch("visible", "main", p.strangerID)

	open := func(head, base string, who *http.Cookie) *httptest.ResponseRecorder {
		return p.send(http.MethodPost, "/api/v1/repos"+p.path+"/pulls", map[string]any{"title": "x", "head_branch": head, "base_branch": base}, who)
	}
	for _, tc := range []struct{ name, hiddenHead, hiddenBase, absentHead, absentBase string }{
		{"hidden head", hiddenBranch, "main", absentBranch, "main"},
		{"hidden base", "visible", hiddenBranch, "visible", absentBranch},
		{"full ref name", "refs/heads/" + hiddenBranch, "main", "refs/heads/" + absentBranch, "main"},
		{"hidden commit", p.hidden, "main", absentSHA, "main"},
		{"head of a hidden pull request", string(service.PullHeadRef(number)), "main", "refs/pull/9/head", "main"},
	} {
		got, want := open(tc.hiddenHead, tc.hiddenBase, p.stranger), open(tc.absentHead, tc.absentBase, p.stranger)
		if got.Code != http.StatusUnprocessableEntity || answer(got) != answer(want) {
			t.Errorf("%s: %d %s, for an absent one: %d %s", tc.name, got.Code, got.Body, want.Code, want.Body)
		}
	}
	// No list would follow a pull request whose head is only a commit.
	if rr := open(p.hidden, "main", p.invited); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a private commit as the head, by somebody who sees it: %d %s", rr.Code, rr.Body)
	}
	if rr := open("visible", "main", p.stranger); rr.Code != http.StatusCreated {
		t.Errorf("a visible pull request: %d %s", rr.Code, rr.Body)
	}
}

func TestPrivatePull_FromAForkShowsNoPrivateCommit(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	fork, err := p.svc.Repo.Fork(ctx, p.repo.OwnerName, p.repo.Name, p.invitedID, p.username(p.invitedID), service.ForkOptions{Name: "fork"})
	if err != nil {
		t.Fatal(err)
	}
	open := func(head string) *httptest.ResponseRecorder {
		return p.send(http.MethodPost, "/api/v1/repos"+p.path+"/pulls", map[string]any{
			"title": "x", "head_branch": head, "base_branch": "main", "head_repo": fork.OwnerName + "/" + fork.Name}, p.invited)
	}

	forkRefs := service.FullView(fork)
	if p.svc.Code.RefHash(ctx, forkRefs, plumbing.NewBranchReferenceName(hiddenBranch)) != "" {
		t.Error("the fork has the private branch")
	}
	// As somebody invited does it: with a push of what they fetched.
	base, into := p.gitDir(p.repo), p.gitDir(fork)
	if out, err := exec.Command("git", "-C", into, "fetch", "-q", base, hiddenBranch+":refs/tags/brought").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := p.svc.Code.CreateBranchAt(ctx, forkRefs, "carries", plumbing.NewHash(p.hidden)); err != nil {
		t.Fatal(err)
	}
	if rr := open("carries"); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a fork's branch with private commits of the base: %d %s", rr.Code, rr.Body)
	}

	lists := store.NewInviteListStore(p.db)
	l, err := lists.Create(ctx, fork.ID, p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, fork.ID, "forks-own", l.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	if _, err := p.svc.Code.CommitFileOnNewBranch(ctx, forkRefs, "main", "forks-own", "own.txt", []byte("own\n"), author, "own"); err != nil {
		t.Fatal(err)
	}
	hidden, absent := open("forks-own"), open("fork-none")
	if hidden.Code != http.StatusUnprocessableEntity || answer(hidden, "forks-own") != answer(absent, "fork-none") {
		t.Errorf("a private branch of the fork: %d %s, an absent one: %d %s", hidden.Code, hidden.Body, absent.Code, absent.Body)
	}
}

func (p *privateRepo) username(id int64) string {
	p.t.Helper()
	u, err := p.svc.User.GetByID(context.Background(), id)
	if err != nil {
		p.t.Fatal(err)
	}
	return u.Username
}

func TestPrivatePull_FollowsItsBranchesLists(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	lists := store.NewInviteListStore(p.db)
	second, err := lists.Create(ctx, p.repo.ID, p.strangerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, p.repo.ID, "other-list", second.ID, &p.strangerID); err != nil {
		t.Fatal(err)
	}
	p.branch("other-list", "main", p.strangerID)

	number := p.openPull("other-list", hiddenBranch, p.owner)
	page := fmt.Sprintf("%s/pulls/%d", p.path, number)
	for who, cookie := range map[string]*http.Cookie{"only on the base's list": p.invited, "only on the head's list": p.stranger} {
		if rr := p.get(page, cookie); rr.Code != http.StatusNotFound {
			t.Errorf("%s: %d", who, rr.Code)
		}
	}
	if _, err := lists.AddMember(ctx, second.ID, p.invitedID, p.strangerID); err != nil {
		t.Fatal(err)
	}
	if rr := p.get(page, p.invited); rr.Code != http.StatusOK {
		t.Errorf("on both lists: %d", rr.Code)
	}

	// A name that a visible pull request already uses becomes a private branch.
	p.branch("reused", "main", p.strangerID)
	reused := p.openPull("reused", "main", p.stranger)
	if _, err := p.svc.Code.DeleteBranch(ctx, service.FullView(p.repo), "reused"); err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, p.repo.ID, "reused", p.list.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	if rr := p.get(fmt.Sprintf("%s/pulls/%d", p.path, reused), p.stranger); rr.Code != http.StatusNotFound {
		t.Errorf("a pull request whose head's name became private: %d", rr.Code)
	}
}

func TestPrivatePull_OnlyInvitedPeopleAreAskedOrAssigned(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	api := fmt.Sprintf("/api/v1/repos%s/pulls/%d", p.path, number)
	for _, path := range []string{"/reviewers", "/assignees"} {
		if rr := p.post(api+path, url.Values{"username": {p.username(p.strangerID)}}, p.invited); rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", path, rr.Code, rr.Body)
		}
		if rr := p.post(api+path, url.Values{"username": {p.repo.OwnerName}}, p.invited); rr.Code != http.StatusNoContent {
			t.Errorf("%s, an administrator: %d %s", path, rr.Code, rr.Body)
		}
	}
	page := p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), p.invited)
	if strings.Contains(page.Body.String(), p.username(p.strangerID)) {
		t.Error("a picker offers somebody who can't see the pull request")
	}
}

func TestPrivateStack_AVisibleMemberSaysNothingOfAHiddenChild(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	p.branch("bottom", "main", p.strangerID)
	if _, err := store.NewInviteListStore(p.db).AddBranch(ctx, p.repo.ID, "child", p.list.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	p.branch("child", "bottom", p.invitedID)
	bottom := p.openPull("bottom", "main", p.stranger)
	child := p.openPull("child", "bottom", p.invited)
	if p.pull(child).StackID == nil {
		t.Fatal("the child joined no stack")
	}

	api := fmt.Sprintf("/api/v1/repos%s/pulls/%d", p.path, bottom)
	number := fmt.Sprintf("/pulls/%d", child)
	if rr := p.get(api+"/stack", p.stranger); rr.Code != http.StatusNotFound {
		t.Errorf("stack for an uninvited writer: %d %s", rr.Code, rr.Body)
	}
	if rr := p.get(api+"/stack", p.invited); rr.Code != http.StatusOK {
		t.Errorf("stack for an invited one: %d %s", rr.Code, rr.Body)
	}
	says := func(when string, rr *httptest.ResponseRecorder) {
		t.Helper()
		if body := rr.Body.String(); strings.Contains(body, number) || strings.Contains(body, "PR of child") || strings.Contains(body, fmt.Sprintf("#%d", child)) {
			t.Errorf("%s names the hidden child", when)
		}
	}
	says("page", p.get(fmt.Sprintf("%s/pulls/%d", p.path, bottom), p.stranger))
	submit := func(numbers ...int) *httptest.ResponseRecorder {
		return p.send(http.MethodPost, "/api/v1/repos"+p.path+"/stacks", map[string]any{"pulls": numbers}, p.stranger)
	}
	if got, want := submit(bottom, child), submit(bottom, 9); strings.ReplaceAll(answer(got), fmt.Sprintf("#%d", child), "") != strings.ReplaceAll(answer(want), "#9", "") {
		t.Errorf("submitting a hidden member: %s, an unused number: %s", got.Body, want.Body)
	}

	merged := p.send(http.MethodPatch, api, map[string]any{"state": "merged", "merge_strategy": "squash"}, p.stranger)
	if merged.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", merged.Code, merged.Body)
	}
	says("merge answer", merged)
	says("page after the merge", p.get(fmt.Sprintf("%s/pulls/%d", p.path, bottom), p.stranger))
	pr := p.pull(child)
	if pr.BaseBranch != "main" || pr.NeedsRestack || !pr.Lists.Hidden() {
		t.Errorf("child after the merge: base %s, needs restack %v (%s), lists %+v", pr.BaseBranch, pr.NeedsRestack, pr.RestackReason, pr.Lists)
	}
}

func TestPrivateStack_ClosingAVisibleMemberSaysNothingOfAHiddenChild(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("bottom", "main", p.strangerID)
	if _, err := store.NewInviteListStore(p.db).AddBranch(context.Background(), p.repo.ID, "child", p.list.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	p.branch("child", "bottom", p.invitedID)
	bottom, child := p.openPull("bottom", "main", p.stranger), p.openPull("child", "bottom", p.invited)
	rr := p.send(http.MethodPatch, fmt.Sprintf("/api/v1/repos%s/pulls/%d", p.path, bottom), map[string]any{"state": "closed"}, p.stranger)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "child") {
		t.Errorf("close: %d %s", rr.Code, rr.Body)
	}
	if pr := p.pull(child); pr.BaseBranch != "main" || pr.StackID != nil || !pr.Lists.Hidden() {
		t.Errorf("child after the close: base %s, stack %v, lists %+v", pr.BaseBranch, pr.StackID, pr.Lists)
	}
}

func TestPrivateBranch_AMergedPullOfTheSameNameCannotDeleteIt(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("reused", "main", p.strangerID)
	number := p.openPull("reused", "main", p.stranger)
	api := fmt.Sprintf("/api/v1/repos%s/pulls/%d", p.path, number)
	if rr := p.send(http.MethodPatch, api, map[string]any{"state": "merged", "merge_strategy": "squash"}, p.stranger); rr.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rr.Code, rr.Body)
	}
	if rr := p.send(http.MethodDelete, api+"/head-branch", nil, p.stranger); rr.Code != http.StatusOK && rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body)
	}
	absent := p.send(http.MethodDelete, api+"/head-branch", nil, p.stranger)
	if _, err := store.NewInviteListStore(p.db).AddBranch(context.Background(), p.repo.ID, "reused", p.list.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	p.branch("reused", hiddenBranch, p.invitedID)
	hidden := p.send(http.MethodDelete, api+"/head-branch", nil, p.stranger)
	if answer(hidden) != answer(absent) {
		t.Errorf("hidden: %d %s, absent: %d %s", hidden.Code, hidden.Body, absent.Code, absent.Body)
	}
	if !p.svc.Code.HasBranch(context.Background(), service.FullView(p.repo), "reused") {
		t.Error("the private branch is gone")
	}
}
