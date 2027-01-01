package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestContributionSettings_OnlyAdministratorsAndNoToken(t *testing.T) {
	p := newPrivateRepo(t)
	outsiderID, outsider := p.outsider("x")
	_, _, admin := p.user("a", model.RoleAdmin)
	name := p.username(outsiderID)
	at := p.path + "/settings/contributions"
	forms := map[string]url.Values{
		at:                        {"pull_requests": {"approved"}, "issues": {"writers"}, "discussions": {"writers"}, "comments": {"everyone"}, "deletion_requests": {"off"}},
		at + "/approved":          {"name": {name}},
		at + "/bans":              {"username": {name}},
		at + "/approved/1/delete": {},
		at + "/bans/1/delete":     {},
	}
	owner := p.scan(`SELECT owner_id FROM repositories WHERE id = $1`, p.repo.ID)
	token, _, err := p.svc.AccessToken.Create(context.Background(), int64(owner), service.NewToken{Name: "all", Scopes: []string{"repo:write"}})
	if err != nil {
		t.Fatal(err)
	}
	for path, form := range forms {
		for who, cookie := range map[string]*http.Cookie{"nobody": {Name: "cz_token"}, "a reader": outsider, "a writer": p.stranger} {
			if rr := p.post(path, form, cookie); rr.Code < 300 || rr.Code == http.StatusSeeOther && !strings.HasPrefix(rr.Header().Get("Location"), "/login") {
				t.Errorf("%s posted to %s: %d", who, path, rr.Code)
			}
		}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+token)
		if rr := serve(p.h, req); rr.Code < 300 || rr.Code == http.StatusSeeOther && rr.Header().Get("Location") == p.path+"/settings" {
			t.Errorf("a token posted to %s: %d %s", path, rr.Code, rr.Header().Get("Location"))
		}
	}
	if n := p.audited("contributions.update") + p.audited("contributions.ban"); n != 0 {
		t.Fatalf("%d changes went through", n)
	}

	for _, path := range []string{at, at + "/approved"} {
		if rr := p.post(path, forms[path], admin); rr.Code != http.StatusSeeOther {
			t.Fatalf("an administrator posted to %s: %d %s", path, rr.Code, rr.Body)
		}
	}
	page := p.get(p.path+"/settings", admin).Body.String()
	for _, want := range []string{`<option value="approved" selected>`, `<option value="off" selected>`, name, "Added by testuser_a", at + "/approved/"} {
		if !strings.Contains(page, want) {
			t.Errorf("the settings page lacks %q", want)
		}
	}
	if rr := p.post(at+"/bans", forms[at+"/bans"], admin); rr.Code != http.StatusSeeOther {
		t.Fatalf("ban: %d %s", rr.Code, rr.Body)
	}
	page = p.get(p.path+"/settings", admin).Body.String()
	if !strings.Contains(page, "Banned by testuser_a") || strings.Contains(page, "Added by testuser_a") {
		t.Error("a ban didn't move the account from one list to the other")
	}
}

func TestContributionSettings_PermissionIsCheckedBeforeTheValues(t *testing.T) {
	p := newPrivateRepo(t)
	_, outsider := p.outsider("x")
	at := p.path + "/settings/contributions"
	for _, path := range []string{at, at + "/approved", at + "/bans"} {
		if rr := p.post(path, url.Values{}, outsider); rr.Code != http.StatusForbidden {
			t.Errorf("a reader posted nothing to %s: %d, want 403", path, rr.Code)
		}
	}
}

func TestContributionSettings_AProblemIsShownInItsForm(t *testing.T) {
	p := newPrivateRepo(t)
	req := httptest.NewRequest(http.MethodPost, p.path+"/settings/contributions/bans", strings.NewReader(url.Values{"username": {p.username(int64(p.scan(`SELECT owner_id FROM repositories WHERE id = $1`, p.repo.ID)))}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRF)
	req.Header.Set("HX-Request", "true")
	rr := serve(p.h, req, &http.Cookie{Name: "csrf_token", Value: testCSRF}, p.owner)
	if rr.Header().Get("HX-Retarget") != "#contribution-bans-form-error" || !strings.Contains(rr.Body.String(), "ban yourself") {
		t.Errorf("%d %v %s", rr.Code, rr.Header(), rr.Body)
	}
}

func TestContributions_PagesSayWhyInPlaceOfTheButton(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	testutil.Exec(t, p.db, `UPDATE repositories SET allow_discussions = true WHERE id = $1`, p.repo.ID)
	authorID, author := p.outsider("o")
	outsiderID, outsider := p.outsider("x")
	bannedID, bannedOne := p.outsider("b")
	p.branch("work", "main", p.strangerID)
	pull := p.openPull("work", "main", author)
	issue, err := p.svc.Issue.Create(ctx, p.repo.OwnerName, p.repo.Name, authorID, "Theirs", "", "public")
	if err != nil {
		t.Fatal(err)
	}
	p.levels(model.ContributionApproved)
	p.ban(bannedID)

	const only = "Only people with write access and approved contributors can "
	issuePage, pullPage := p.api("/issues/%d", issue.Number), p.api("/pulls/%d", pull)
	issuePage, pullPage = strings.TrimPrefix(issuePage, "/api/v1/repos"), strings.TrimPrefix(pullPage, "/api/v1/repos")
	for path, tc := range map[string]struct{ sentence, control string }{
		p.path + "/pulls":               {only + "open pull requests here.", p.path + `/pulls/new"`},
		p.path + "/issues":              {only + "open issues here.", p.path + `/issues/new"`},
		p.path + "/discussions":         {only + "start discussions here.", p.path + `/discussions/new"`},
		p.path + "/compare/main...work": {only + "open pull requests here.", ""},
		issuePage:                       {only + "comment here.", `name="body"`},
		pullPage + "/conversation":      {only + "comment here.", `name="body"`},
	} {
		shown := func(who *http.Cookie) string {
			rr := p.get(path, who)
			if rr.Code != http.StatusOK {
				t.Fatalf("%s: %d", path, rr.Code)
			}
			return strings.ReplaceAll(rr.Body.String(), "&#39;", "'")
		}
		if page := shown(outsider); !strings.Contains(page, tc.sentence) || tc.control != "" && strings.Contains(page, tc.control) {
			t.Errorf("%s doesn't refuse an outsider", path)
		}
		if page := shown(nil); !strings.Contains(page, tc.sentence) || !strings.Contains(page, ">Sign in</a>") {
			t.Errorf("%s doesn't tell a visitor to sign in", path)
		}
		if page := shown(bannedOne); !strings.Contains(page, banned) || tc.control != "" && strings.Contains(page, tc.control) {
			t.Errorf("%s doesn't refuse a banned person", path)
		}
		if page := shown(p.stranger); strings.Contains(page, only) || tc.control != "" && !strings.Contains(page, tc.control) {
			t.Errorf("%s refuses a writer", path)
		}
	}
	if page := p.get(issuePage, author).Body.String(); strings.Contains(page, only+"comment") || !strings.Contains(page, `name="body"`) {
		t.Error("the author can't comment on their own issue")
	}
	p.approve(outsiderID)
	if page := p.get(p.path+"/pulls", outsider).Body.String(); strings.Contains(page, only) || !strings.Contains(page, p.path+`/pulls/new"`) {
		t.Error("an approved contributor is refused")
	}
}

func TestContributions_AFormSentAfterTheLevelChangedKeepsItsText(t *testing.T) {
	p := newPrivateRepo(t)
	testutil.Exec(t, p.db, `UPDATE repositories SET allow_discussions = true WHERE id = $1`, p.repo.ID)
	p.branch("work", "main", p.strangerID)
	_, outsider := p.outsider("x")
	p.levels(model.ContributionWriters)
	for path, form := range map[string]url.Values{
		"/issues/new":      {"title": {"My long title"}, "body": {"My long text"}},
		"/discussions/new": {"title": {"My long title"}, "body": {"My long text"}, "category_id": {"1"}},
		"/pulls/new":       {"title": {"My long title"}, "body": {"My long text"}, "head": {"work"}, "base": {"main"}, "head_branch": {"work"}, "base_branch": {"main"}},
	} {
		rr := p.post(p.path+path, form, outsider)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "Only people with write access can ") ||
			!strings.Contains(rr.Body.String(), "My long title") || !strings.Contains(rr.Body.String(), "My long text") {
			t.Errorf("%s: %d, or the text is gone", path, rr.Code)
		}
	}
}

func TestBan_TheTeamIsToldThePullRequestStoppedFollowing(t *testing.T) {
	p := newPrivateRepo(t)
	authorID, author := p.outsider("o")
	p.branch("work", "main", p.strangerID)
	number := p.openPull("work", "main", author)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET head_repo_id = NULL, head_repo_label = 'gone/fork' WHERE repo_id = $1 AND number = $2`, p.repo.ID, number)
	page := strings.TrimPrefix(p.api("/pulls/%d", number), "/api/v1/repos")
	const note = "New pushes don't reach this pull request"
	shown := func(who *http.Cookie) bool {
		return strings.Contains(strings.ReplaceAll(p.get(page, who).Body.String(), "&#39;", "'"), note)
	}
	if shown(p.owner) {
		t.Error("the note is there without a ban")
	}
	p.ban(authorID)
	if !shown(p.owner) || !shown(p.stranger) {
		t.Error("the team isn't told")
	}
	if shown(author) || shown(nil) {
		t.Error("the note is shown to people without write access")
	}
}

func TestCollaborators_ABannedOneStaysMarkedAndKeepsTheRole(t *testing.T) {
	p := newPrivateRepo(t)
	id, _, _ := p.user("w", model.RoleWriter)
	const note = "Can only read until the ban is lifted."
	settings := func() string { return p.get(p.path+"/settings", p.owner).Body.String() }

	if strings.Contains(settings(), note) {
		t.Fatal("marked before the ban")
	}
	if rr := p.post(p.path+"/settings/contributions/bans", url.Values{"username": {p.username(id)}}, p.owner); rr.Code != http.StatusSeeOther {
		t.Fatalf("ban: %d %s", rr.Code, rr.Body)
	}
	if n := strings.Count(settings(), note); n != 1 {
		t.Errorf("%d collaborators marked as banned, want 1", n)
	}
	if n := p.scan(`SELECT COUNT(*) FROM permissions WHERE repo_id = $1 AND user_id = $2 AND role = 'writer'`, p.repo.ID, id); n != 1 {
		t.Error("the ban took the role")
	}
}

func TestBan_CanTakeTheCollaboratorRoleToo(t *testing.T) {
	p := newPrivateRepo(t)
	id, _, _ := p.user("w", model.RoleWriter)
	ban := url.Values{"username": {p.username(id)}, "remove_collaborator": {"1"}}
	if rr := p.post(p.path+"/settings/contributions/bans", ban, p.owner); rr.Code != http.StatusSeeOther {
		t.Fatalf("ban: %d %s", rr.Code, rr.Body)
	}
	if n := p.scan(`SELECT COUNT(*) FROM permissions WHERE repo_id = $1 AND user_id = $2`, p.repo.ID, id); n != 0 {
		t.Error("the role stayed")
	}
	if n := p.scan(`SELECT COUNT(*) FROM repo_bans WHERE repo_id = $1 AND user_id = $2`, p.repo.ID, id); n != 1 {
		t.Error("no ban")
	}
	if n := p.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'contributions.ban' AND target_id = $1 AND metadata->>'removed_role' = 'writer'`, p.repo.ID); n != 1 {
		t.Error("the audit log doesn't name the removed role")
	}
}

func TestBan_AnAdministratorCannotTakeAnotherOnesRoleWithIt(t *testing.T) {
	p := newPrivateRepo(t)
	id, _, _ := p.user("b", model.RoleAdmin)
	_, _, admin := p.user("a", model.RoleAdmin)
	p.post(p.path+"/settings/contributions/bans", url.Values{"username": {p.username(id)}, "remove_collaborator": {"1"}}, admin)
	if n := p.scan(`SELECT COUNT(*) FROM permissions WHERE repo_id = $1 AND user_id = $2 AND role = 'admin'`, p.repo.ID, id); n != 1 {
		t.Error("an administrator removed another one")
	}
}
