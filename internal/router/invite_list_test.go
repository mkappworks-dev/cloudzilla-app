package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type listAnswer struct {
	ID        int64
	CanManage bool  `json:"can_manage"`
	OpenPulls []int `json:"open_pulls"`
	Branches  []struct {
		Name  string
		Pulls []int
	}
	Members []struct {
		Username  string
		Creator   bool
		HasAccess bool `json:"has_access"`
	}
}

func (l listAnswer) names() []string {
	var out []string
	for _, b := range l.Branches {
		out = append(out, b.Name)
	}
	return out
}

func (p *privateRepo) user(kind string, role model.Role) (int64, string, *http.Cookie) {
	p.t.Helper()
	suffix := kind + testutil.UniqueSuffix(p.t)
	id := testutil.SeedUser(p.t, p.db, suffix)
	if role != "" {
		if err := store.NewRepoStore(p.db).AddPermission(context.Background(), p.repo.ID, id, string(role)); err != nil {
			p.t.Fatal(err)
		}
	}
	name := "testuser_" + suffix
	return id, name, &http.Cookie{Name: "cz_token", Value: makeJWT(p.t, id, name)}
}

func (p *privateRepo) api(format string, args ...any) string {
	return "/api/v1/repos" + p.path + fmt.Sprintf(format, args...)
}

func (p *privateRepo) readList(id int64, who *http.Cookie) listAnswer {
	p.t.Helper()
	rr := p.get(p.api("/invite-lists/%d", id), who)
	var l listAnswer
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &l) != nil {
		p.t.Fatalf("read list: %d %s", rr.Code, rr.Body)
	}
	return l
}

func (p *privateRepo) want(rr *httptest.ResponseRecorder, code int, what string) {
	p.t.Helper()
	if rr.Code != code {
		body := rr.Body.String()
		p.t.Errorf("%s: %d %s, want %d", what, rr.Code, body[:min(len(body), 300)], code)
	}
}

func TestInviteList_WhoManagesIt(t *testing.T) {
	p := newPrivateRepo(t)
	_, reader, readerCookie := p.user("r", model.RoleReader)
	_, other, _ := p.user("x", model.RoleReader)
	member := func(name string) string { return p.api("/invite-lists/%d/members/%s", p.list.ID, name) }

	p.want(p.send(http.MethodPut, member(reader), nil, p.invited), http.StatusOK, "the creator invites")
	p.want(p.get(p.path+"/tree/"+hiddenBranch, readerCookie), http.StatusOK, "the invited reader opens the branch")
	p.want(p.send(http.MethodPut, member(other), nil, p.owner), http.StatusOK, "the owner invites")

	for who, tc := range map[string]struct {
		cookie *http.Cookie
		code   int
	}{"an invited reader": {readerCookie, http.StatusForbidden}, "an uninvited writer": {p.stranger, http.StatusNotFound}, "a visitor": {nil, http.StatusUnauthorized}} {
		p.want(p.send(http.MethodPut, member(other), nil, tc.cookie), tc.code, who+" invites")
		p.want(p.send(http.MethodDelete, member(other), nil, tc.cookie), tc.code, who+" removes")
		p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, tc.cookie), tc.code, who+" makes it visible")
	}
	hidden, absent := p.get(p.api("/invite-lists/%d", p.list.ID), p.stranger), p.get(p.api("/invite-lists/%d", p.list.ID+1000), p.stranger)
	if hidden.Code != http.StatusNotFound || answer(hidden) != answer(absent) {
		t.Errorf("a hidden list answers %d %s, an absent one %d %s", hidden.Code, hidden.Body, absent.Code, absent.Body)
	}
	if body := p.get(p.api("/invite-lists"), p.stranger).Body.String(); strings.TrimSpace(body) != "[]" {
		t.Errorf("an uninvited writer's lists: %s", body)
	}

	testutil.Exec(t, p.db, `UPDATE permissions SET role = 'reader' WHERE repo_id = $1 AND user_id = $2`, p.repo.ID, p.invitedID)
	p.want(p.send(http.MethodDelete, member(other), nil, p.invited), http.StatusForbidden, "the creator without write access removes")
	if p.readList(p.list.ID, p.invited).CanManage {
		t.Error("the list tells a creator without write access that they manage it")
	}
	p.want(p.send(http.MethodDelete, member(reader), nil, p.owner), http.StatusOK, "the owner removes")
	p.want(p.get(p.path+"/tree/"+hiddenBranch, readerCookie), http.StatusNotFound, "the removed reader opens the branch")
}

func TestInviteList_Tokens(t *testing.T) {
	p := newPrivateRepo(t)
	_, reader, _ := p.user("r", model.RoleReader)
	bearers := map[string]string{
		"oauth":           grantOAuthToken(t, p.svc, p.invitedID, model.ScopeRepoRead, model.ScopeRepoWrite),
		"pull requests":   mintPAT(t, p.svc, p.invitedID, model.ScopePullsWrite),
		"read-only":       mintPAT(t, p.svc, p.invitedID, model.ScopeRepoRead),
		"uninvited write": mintPAT(t, p.svc, p.strangerID, model.ScopeRepoWrite),
	}
	bearer := func(token, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(p.h, req)
	}
	for name, token := range bearers {
		for _, r := range [][2]string{
			{http.MethodPut, p.api("/invite-lists/%d/members/x", p.list.ID)}, {http.MethodDelete, p.api("/invite-lists/%d/members/x", p.list.ID)},
			{http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID)}, {http.MethodPost, p.api("/branches/make-private?name=" + hiddenBranch)},
		} {
			want := http.StatusForbidden
			if name == "uninvited write" {
				want = http.StatusNotFound
			}
			p.want(bearer(token, r[0], r[1]), want, name+" "+r[0]+" "+r[1])
		}
	}
	for _, path := range []string{p.api("/invite-lists"), p.api("/invite-lists/%d", p.list.ID)} {
		p.want(bearer(bearers["oauth"], http.MethodGet, path), http.StatusForbidden, "an OAuth app reads "+path)
		p.want(bearer(bearers["read-only"], http.MethodGet, path), http.StatusOK, "a read-only token reads "+path)
	}
	p.want(bearer(mintPAT(t, p.svc, p.invitedID, model.ScopeRepoWrite), http.MethodPut, p.api("/invite-lists/%d/members/%s", p.list.ID, reader)), http.StatusOK, "the creator's token invites")
}

func TestInviteList_InviteSaysNothingOfAccounts(t *testing.T) {
	p := newPrivateRepo(t)
	testutil.Exec(t, p.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, p.repo.ID)
	outsiderID, outsider, _ := p.user("z", "")
	invite := func(name string) *httptest.ResponseRecorder {
		return p.send(http.MethodPut, p.api("/invite-lists/%d/members/%s", p.list.ID, name), nil, p.invited)
	}
	exists, absent := invite(outsider), invite("nobody-at-all")
	if exists.Code != http.StatusUnprocessableEntity || answer(exists, outsider) != answer(absent, "nobody-at-all") {
		t.Errorf("an account without access: %d %s; no account: %d %s", exists.Code, exists.Body, absent.Code, absent.Body)
	}
	var n int
	if err := p.db.QueryRow(`SELECT COUNT(*) FROM invite_list_members WHERE user_id = $1`, outsiderID).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d invites stored, %v", n, err)
	}
}

func TestInviteList_SleepsWithRepositoryAccess(t *testing.T) {
	e := newSCIMGroupEnv(t)
	ctx := context.Background()
	group := e.createGroup(`{"displayName":"Eng"}`)
	e.mapSCIM(group, "acme/red")
	scimID, jo := e.create("jo@corp.test.invalid", "ext-jo")
	member := `[{"value":"` + scimID + `"}]`
	e.patchGroup(group, groupPatch("add", "members", member))
	name := e.column(jo, "username")

	repo, err := e.svc.Org.CreateRepo(ctx, e.org, e.owner, "src", "", true, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"red", "blue"} {
		testutil.Exec(t, e.db, `INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'reader')`, e.teams[team], repo.ID)
	}
	view, err := e.svc.RefAccess.View(ctx, repo, &e.owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Code.CreateBranch(ctx, view.CreatingPrivate(0), hiddenBranch, "main"); err != nil {
		t.Fatal(err)
	}
	lists, err := e.svc.InviteList.List(ctx, repo, e.owner)
	if err != nil || len(lists) != 1 {
		t.Fatalf("lists = %v, %v", lists, err)
	}
	id := lists[0].ID
	check := func(when string, awake bool) {
		t.Helper()
		d, err := e.svc.InviteList.Get(ctx, repo, e.owner, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.People) != 2 || slices.Contains(d.Awake(), name) != awake {
			t.Errorf("%s: people = %+v, want awake %v", when, d.People, awake)
		}
		want := http.StatusNotFound
		if awake {
			want = http.StatusOK
		}
		if code := e.as(jo, http.MethodGet, "/acme/src/tree/"+hiddenBranch, nil); code != want {
			t.Errorf("%s: the branch answers %d, want %d", when, code, want)
		}
	}
	inTeam := func(in bool) {
		t.Helper()
		method, path := http.MethodPost, "/api/v1/orgs/acme/teams/blue/members"
		if !in {
			method, path = http.MethodDelete, path+"/"+name
		}
		if code := e.as(e.owner, method, path, url.Values{"username": {name}}); code >= 300 {
			t.Fatalf("%s %s = %d", method, path, code)
		}
	}
	if err := e.svc.InviteList.Invite(ctx, repo, e.owner, id, name); err != nil {
		t.Fatal(err)
	}
	check("in a SCIM group", true)
	e.patchGroup(group, groupPatch("remove", "members", member))
	check("out of the SCIM group", false)

	e.source(model.GroupSourceSAML)
	e.mapGroup("eng", "acme/red")
	e.signIn(jo, "eng")
	check("in a SAML group", true)
	e.signIn(jo)
	check("out of the SAML group", false)

	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, e.org, jo)
	inTeam(true)
	check("in a team", true)
	inTeam(false)
	check("out of the team", false)
}

func TestInviteList_MakeVisibleLeavesFinishedPullsHidden(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("merged-one", hiddenBranch, p.invitedID)
	p.branch("closed-one", hiddenBranch, p.invitedID)
	open, merged, closed := p.openPull(hiddenBranch, "main", p.invited), p.openPull("merged-one", hiddenBranch, p.invited), p.openPull("closed-one", hiddenBranch, p.invited)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, p.pull(merged).ID)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, p.pull(closed).ID)

	l := p.readList(p.list.ID, p.invited)
	if got := l.names(); !slices.Equal(got, []string{"closed-one", "merged-one", hiddenBranch}) || !slices.Equal(l.Branches[2].Pulls, []int{open}) {
		t.Errorf("the list = %+v", l)
	}
	p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, p.invited), http.StatusOK, "make visible")
	for number, code := range map[int]int{open: http.StatusOK, merged: http.StatusNotFound, closed: http.StatusNotFound} {
		p.want(p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), p.stranger), code, fmt.Sprintf("#%d for a stranger", number))
		p.want(p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), p.invited), http.StatusOK, fmt.Sprintf("#%d for the creator", number))
	}
	p.want(p.get(p.path+"/tree/"+hiddenBranch, nil), http.StatusOK, "the branch for a visitor")
	if live := p.privateBranches(); len(live) != 0 {
		t.Errorf("still private: %v", live)
	}
}

func TestPrivateBranch_CreatedOnTheWeb(t *testing.T) {
	p := newPrivateRepo(t)
	create := func(form url.Values, who *http.Cookie) *httptest.ResponseRecorder {
		return p.post(p.api("/branches"), form, who)
	}
	rr := create(url.Values{"name": {"quiet"}, "private": {"true"}}, p.stranger)
	var made struct {
		Private bool
		ID      int64 `json:"invite_list_id"`
	}
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &made) != nil || !made.Private || made.ID == 0 || made.ID == p.list.ID {
		t.Fatalf("create: %d %s", rr.Code, rr.Body)
	}
	if l := p.readList(made.ID, p.stranger); !l.CanManage || !slices.Equal(l.names(), []string{"quiet"}) || len(l.Members) != 1 || !l.Members[0].Creator {
		t.Errorf("the list = %+v", l)
	}
	p.want(p.get(p.path+"/tree/quiet", p.invited), http.StatusNotFound, "somebody on another list")
	p.want(p.get(p.path+"/tree/quiet", p.owner), http.StatusOK, "the owner")
	p.want(create(url.Values{"name": {"odd"}, "private": {"maybe"}}, p.stranger), http.StatusBadRequest, "an odd value")

	for who, want := range map[*http.Cookie]string{p.owner: `"private":true`, p.stranger: `"private":true`} {
		if body := p.get(p.api("/branches/quiet"), who).Body.String(); !strings.Contains(body, want) || !strings.Contains(body, fmt.Sprintf(`"invite_list_id":%d`, made.ID)) {
			t.Errorf("the branch in the API: %s", body)
		}
	}
	if body := p.get(p.api("/branches/main"), nil).Body.String(); !strings.Contains(body, `"private":false`) || strings.Contains(body, "invite_list_id") {
		t.Errorf("main in the API: %s", body)
	}
	var names int
	if err := p.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'private_branch.create' AND metadata::text NOT LIKE '%quiet%' AND (metadata->>'invite_list_id')::bigint = $1`, made.ID).Scan(&names); err != nil || names != 1 {
		t.Errorf("%d audit entries, %v", names, err)
	}
}

func TestPrivateBranch_RestoredAsPrivate(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	number := p.openPull(hiddenBranch, "main", p.invited)
	pr := p.pull(number)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'merged', merged_head_sha = $2 WHERE id = $1`, pr.ID, p.hidden)
	p.want(p.send(http.MethodDelete, p.api("/pulls/%d/head-branch", number), nil, p.invited), http.StatusOK, "delete")
	if live := p.privateBranches(); len(live) != 0 {
		t.Fatalf("private after the delete: %v", live)
	}

	p.want(p.post(p.api("/branches"), url.Values{"name": {"from-head"}, "from": {p.hidden}}, p.invited), http.StatusCreated, "a branch from the hidden head")
	if live := p.privateBranches(); live["from-head"] != p.list.ID {
		t.Errorf("a branch from a hidden pull request's head is on list %d", live["from-head"])
	}

	p.want(p.send(http.MethodPost, p.api("/pulls/%d/head-branch", number), nil, p.invited), http.StatusCreated, "restore")
	if live := p.privateBranches(); live[hiddenBranch] != p.list.ID {
		t.Errorf("restored on list %d", live[hiddenBranch])
	}
	if at := p.svc.Code.RefHash(ctx, service.FullView(p.repo), plumbing.NewBranchReferenceName(hiddenBranch)); at != p.hidden {
		t.Errorf("restored at %s", at)
	}
}

func TestPrivateBranch_MakePrivate(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	readerID, reader, readerCookie := p.user("r", model.RoleWriter)
	for name, from := range map[string]string{"fix": "main", "other": "main"} {
		p.branch(name, from, p.strangerID)
	}
	p.branch("fix-tests", "fix", readerID)
	p.branch("copy", "fix", p.strangerID)
	number, above := p.openPull("fix", "main", p.stranger), p.openPull("fix-tests", "fix", readerCookie)
	testutil.Exec(t, p.db, `INSERT INTO events (actor_id, actor_name, repo_id, repo_name, owner_name, event_type, payload) VALUES
		($1, 'x', $2, 'src', 'o', 'pr_opened', jsonb_build_object('number', $3::int))`, p.strangerID, p.repo.ID, number)
	make := func(name string, who *http.Cookie) *httptest.ResponseRecorder {
		return p.post(p.api("/branches/make-private"), url.Values{"name": {name}}, who)
	}

	p.want(make("fix", p.invited), http.StatusForbidden, "a writer who never pushed it")
	p.want(make("main", p.owner), http.StatusUnprocessableEntity, "the default branch")
	p.want(make(hiddenBranch, p.owner), http.StatusUnprocessableEntity, "a private branch")
	hidden, absent := make(hiddenBranch, p.stranger), make(absentBranch, p.stranger)
	if hidden.Code != http.StatusNotFound || answer(hidden) != answer(absent) {
		t.Errorf("a hidden branch: %d %s, an absent one: %d %s", hidden.Code, hidden.Body, absent.Code, absent.Body)
	}

	dialog := p.get(p.path+"/refs/make-private?name=fix", p.owner)
	p.want(dialog, http.StatusOK, "the dialog")
	if body := dialog.Body.String(); !strings.Contains(body, ">fix-tests<") || !strings.Contains(body, ">copy<") || strings.Contains(body, ">other<") || strings.Contains(body, ">"+hiddenBranch+"<") {
		t.Errorf("the dialog: %s", body)
	}

	rr := make("fix", p.owner)
	var l listAnswer
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &l) != nil {
		t.Fatalf("make private: %d %s", rr.Code, rr.Body)
	}
	if !slices.Equal(l.names(), []string{"fix", "fix-tests"}) || len(l.Members) != 3 || l.Members[2].Username != reader {
		t.Errorf("the list = %+v", l)
	}
	for _, n := range []int{number, above} {
		p.want(p.get(fmt.Sprintf("%s/pulls/%d", p.path, n), p.invited), http.StatusNotFound, "the pull request for others")
		p.want(p.get(fmt.Sprintf("%s/pulls/%d", p.path, n), readerCookie), http.StatusOK, "the pull request for an author")
	}
	p.want(p.get(p.path+"/tree/fix-tests", nil), http.StatusNotFound, "the branch above for a visitor")
	p.want(p.get(p.path+"/tree/copy", nil), http.StatusOK, "the copy for a visitor")
	var left int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events WHERE repo_id = $1 AND (payload->>'branch' = 'fix' OR payload->>'number' = $2)`, p.repo.ID, fmt.Sprint(number)).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d feed entries left, %v", left, err)
	}
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events WHERE repo_id = $1 AND payload->>'branch' = 'other'`, p.repo.ID).Scan(&left); err != nil || left != 1 {
		t.Errorf("%d entries of another branch, %v", left, err)
	}
}

func TestPrivateBranch_MakePrivateUnderAPrivateChild(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("base", "main", p.strangerID)
	v, err := p.svc.RefAccess.View(context.Background(), p.repo, &p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.svc.Code.CreateBranch(context.Background(), v.CreatingPrivate(p.list.ID), "child", "base"); err != nil {
		t.Fatal(err)
	}
	rr := p.post(p.api("/branches/make-private"), url.Values{"name": {"base"}}, p.stranger)
	if p.want(rr, http.StatusUnprocessableEntity, "somebody who isn't on the child's list"); strings.Contains(rr.Body.String(), "child") {
		t.Errorf("the refusal names the child: %s", rr.Body)
	}
	p.want(p.post(p.api("/branches/make-private"), url.Values{"name": {"base"}}, p.owner), http.StatusOK, "the owner")
	if live := p.privateBranches(); live["base"] != p.list.ID {
		t.Errorf("the branch is on list %d, want the child's %d", live["base"], p.list.ID)
	}
}

func TestPrivateBranch_PagesOfThoseWhoSeeIt(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	page := fmt.Sprintf("%s/pulls/%d", p.path, number)
	open := p.api("/invite-lists/%d", p.list.ID)
	for path, want := range map[string]string{p.path + "/refs": open, page: open, p.path + "/pulls": `aria-label="Private"`, p.path: "proactiveAuth", p.path + "/tree/main": "proactiveAuth"} {
		if body := p.get(path, p.invited).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s doesn't hold %s for the creator", path, want)
		}
		if body := p.get(path, p.stranger).Body.String(); strings.Contains(body, want) {
			t.Errorf("%s holds %s for an uninvited writer", path, want)
		}
	}
	if body := p.get(p.api("/pulls/%d", number), p.invited).Body.String(); !strings.Contains(body, `"private":true`) {
		t.Errorf("the pull request in the API: %s", body)
	}
	testutil.Exec(t, p.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, p.repo.ID)
	if strings.Contains(p.get(p.path, p.invited).Body.String(), "proactiveAuth") {
		t.Error("a private repository, which asks for credentials, shows the hint")
	}
}

func TestInviteList_NamesThePullsThatBecomeVisible(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	lists := store.NewInviteListStore(p.db)
	other, err := lists.Create(ctx, p.repo.ID, p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	for number, pull := range map[int]struct {
		state, head string
		onHead      *int64
		onBase      *int64
	}{
		101: {"open", hiddenBranch, &p.list.ID, nil},
		102: {"open", "from-a-fork", nil, &p.list.ID},
		103: {"open", "deleted", &p.list.ID, nil},
		104: {"open", "two-lists", &p.list.ID, &other.ID},
		105: {"closed", "closed", &p.list.ID, nil},
		106: {"open", "elsewhere", &other.ID, nil},
	} {
		testutil.Exec(t, p.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, head_list_id, base_list_id)
			VALUES ($1, $2, $3, 't', $4, $5, 'main', $6, $7)`, p.repo.ID, number, p.invitedID, pull.state, pull.head, pull.onHead, pull.onBase)
	}
	named := p.readList(p.list.ID, p.invited).OpenPulls
	if want := []int{101, 102, 103}; !slices.Equal(named, want) {
		t.Errorf("the list names %v, want %v", named, want)
	}
	visible := func() (out []int) {
		for number := 101; number <= 106; number++ {
			if _, err := p.svc.Pull.Get(ctx, p.repo.OwnerName, p.repo.Name, number, nil); err == nil {
				out = append(out, number)
			}
		}
		return out
	}
	if got := visible(); got != nil {
		t.Errorf("visible before: %v", got)
	}
	p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, p.invited), http.StatusOK, "make visible")
	if got := visible(); !slices.Equal(got, named) {
		t.Errorf("visible after: %v, want the named %v", got, named)
	}
}

func TestInviteListDialog_NamesEveryPullThatBecomesVisible(t *testing.T) {
	p := newPrivateRepo(t)
	other, err := store.NewInviteListStore(p.db).Create(context.Background(), p.repo.ID, p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	pull := func(number int, head string, onHead, onBase *int64) {
		testutil.Exec(t, p.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, head_list_id, base_list_id)
			VALUES ($1, $2, $3, 't', 'open', $4, 'main', $5, $6)`, p.repo.ID, number, p.invitedID, head, onHead, onBase)
	}
	dialog := func() (shown, confirm string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, p.api("/invite-lists/%d", p.list.ID), nil)
		req.Header.Set("HX-Request", "true")
		rr := serve(p.h, req, p.invited)
		p.want(rr, http.StatusOK, "the dialog")
		shown, confirm, _ = strings.Cut(html.UnescapeString(rr.Body.String()), `hx-confirm="`)
		return shown, confirm
	}
	wantPulls := func(where, text string, want ...int) {
		t.Helper()
		var got []int
		for _, m := range regexp.MustCompile(`/pulls/(\d+)"`).FindAllStringSubmatch(text, -1) {
			n, _ := strconv.Atoi(m[1])
			got = append(got, n)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s names %v, want %v", where, got, want)
		}
	}

	shown, confirm := dialog()
	wantPulls("the dialog of a lone branch", shown)
	if !strings.Contains(confirm, "will see the branch with its commits and Runs. This") {
		t.Errorf("a branch without pull requests: %.200s", confirm)
	}

	pull(101, hiddenBranch, &p.list.ID, nil)
	shown, confirm = dialog()
	wantPulls("the dialog of a lone branch", shown)
	wantPulls("the question", confirm, 101)
	if !strings.Contains(confirm, "and one open pull request with its whole conversation.") {
		t.Errorf("one pull request: %.250s", confirm)
	}

	pull(102, "from-a-fork", nil, &p.list.ID)
	pull(103, "deleted", &p.list.ID, nil)
	pull(104, hiddenBranch, &p.list.ID, &other.ID)
	shown, confirm = dialog()
	wantPulls("the dialog", shown, 101, 102, 103)
	wantPulls("the question", confirm, 101, 102, 103)
	if !strings.Contains(confirm, "and 3 open pull requests with their whole conversations.") {
		t.Errorf("three pull requests: %.250s", confirm)
	}
	if !strings.Contains(shown, "lets them see everything above;") {
		t.Error("the invite hint leaves out the other pull requests")
	}

	testutil.Exec(t, p.db, `UPDATE private_branches SET deleted_at = NOW() WHERE list_id = $1`, p.list.ID)
	shown, confirm = dialog()
	wantPulls("the dialog without a branch", shown, 101, 102, 103)
	if confirm != "" {
		t.Error("a list without a branch offers Make visible")
	}
}
