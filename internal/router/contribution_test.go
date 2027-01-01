package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *privateRepo) outsider(kind string) (int64, *http.Cookie) {
	p.t.Helper()
	suffix := kind + testutil.UniqueSuffix(p.t)
	id := testutil.SeedUser(p.t, p.db, suffix)
	return id, &http.Cookie{Name: "cz_token", Value: makeJWT(p.t, id, "testuser_"+suffix)}
}

func (p *privateRepo) levels(l model.ContributionLevel) {
	p.t.Helper()
	if err := p.svc.Contribution.SetLevels(context.Background(), p.repo.ID, model.ContributionLevels{PullRequests: l, Issues: l, Discussions: l, Comments: l}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *privateRepo) approve(id int64) {
	p.t.Helper()
	if _, err := store.NewContributionStore(p.db).AddApproved(context.Background(), p.repo.ID, model.BranchAllowance{UserID: &id}, p.invitedID); err != nil {
		p.t.Fatal(err)
	}
}

func apiMessage(rr *httptest.ResponseRecorder) string {
	var out struct{ Error string }
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return out.Error
}

func TestContributions_CreatingIsRefusedOnEveryPath(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("work", "main", p.strangerID)
	testutil.Exec(t, p.db, `UPDATE repositories SET allow_discussions = true WHERE id = $1`, p.repo.ID)
	var category int64
	if err := p.db.QueryRow(`SELECT id FROM discussion_categories ORDER BY id LIMIT 1`).Scan(&category); err != nil {
		t.Fatal(err)
	}
	_, outsider := p.outsider("x")
	approvedID, approved := p.outsider("a")
	p.approve(approvedID)

	paths := []struct {
		name, sentence string
		send           func(who *http.Cookie) *httptest.ResponseRecorder
		api            bool
	}{
		{"pull request by the API", "open pull requests here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/pulls"), map[string]any{"title": "t", "head_branch": "work", "base_branch": "main"}, who)
		}, true},
		{"pull request by the form", "open pull requests here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.path+"/pulls/new", url.Values{"title": {"kept title"}, "body": {"kept body"}, "head_branch": {"work"}, "base_branch": {"main"}}, who)
		}, false},
		{"issue by the API", "open issues here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/issues"), map[string]any{"title": "t"}, who)
		}, true},
		{"issue by the form", "open issues here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.path+"/issues/new", url.Values{"title": {"t"}, "body": {"kept body"}}, who)
		}, false},
		{"discussion by the API", "start discussions here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/discussions"), map[string]any{"title": "t", "body": "b", "category_id": category}, who)
		}, true},
		{"discussion by the form", "start discussions here.", func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.path+"/discussions/new", url.Values{"title": {"t"}, "body": {"kept body"}, "category_id": {strconv.FormatInt(category, 10)}}, who)
		}, false},
	}
	count := func() int {
		return p.scan(`SELECT (SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1) + (SELECT COUNT(*) FROM issues WHERE repo_id = $1) + (SELECT COUNT(*) FROM discussions WHERE repo_id = $1)`, p.repo.ID)
	}
	for _, tc := range paths {
		for _, who := range []struct {
			name   string
			cookie *http.Cookie
			passes map[model.ContributionLevel]bool
		}{
			{"an outsider", outsider, map[model.ContributionLevel]bool{model.ContributionEveryone: true}},
			{"an approved contributor", approved, map[model.ContributionLevel]bool{model.ContributionEveryone: true, model.ContributionApproved: true}},
			{"a writer", p.stranger, map[model.ContributionLevel]bool{model.ContributionEveryone: true, model.ContributionApproved: true, model.ContributionWriters: true}},
		} {
			for _, level := range []model.ContributionLevel{model.ContributionEveryone, model.ContributionApproved, model.ContributionWriters} {
				p.levels(level)
				before := count()
				rr := tc.send(who.cookie)
				created := count() - before
				if who.passes[level] {
					if created != 1 || rr.Code >= 400 {
						t.Errorf("%s as %s at %s: %d, created %d: %s", tc.name, who.name, level, rr.Code, created, clip(rr.Body.String()))
					}
					testutil.Exec(t, p.db, `DELETE FROM pull_requests WHERE repo_id = $1`, p.repo.ID)
					continue
				}
				who2 := "Only people with write access can "
				if level == model.ContributionApproved {
					who2 = "Only people with write access and approved contributors can "
				}
				if created != 0 || rr.Code != http.StatusForbidden {
					t.Errorf("%s as %s at %s: %d, created %d", tc.name, who.name, level, rr.Code, created)
				}
				if tc.api && apiMessage(rr) != who2+tc.sentence {
					t.Errorf("%s as %s at %s says %q", tc.name, who.name, level, apiMessage(rr))
				}
				if body := rr.Body.String(); !tc.api && (!strings.Contains(body, who2+tc.sentence) || !strings.Contains(body, "kept body")) {
					t.Errorf("%s as %s at %s lost the sentence or the text", tc.name, who.name, level)
				}
			}
		}
	}

	p.levels(model.ContributionApproved)
	for _, form := range []string{"/pulls/new", "/issues/new", "/discussions/new"} {
		rr := p.get(p.path+form, outsider)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "approved contributors can") || strings.Contains(rr.Body.String(), `name="title"`) {
			t.Errorf("GET %s as an outsider: %d", form, rr.Code)
		}
		if rr := p.get(p.path+form, approved); rr.Code != http.StatusOK {
			t.Errorf("GET %s as an approved contributor: %d", form, rr.Code)
		}
	}
}

func TestContributions_ARefusalDoesNotTellAHiddenBranchFromAMissingOne(t *testing.T) {
	p := newPrivateRepo(t)
	_, outsider := p.outsider("x")
	approvedID, approved := p.outsider("a")
	p.approve(approvedID)
	p.levels(model.ContributionApproved)
	for who, cookie := range map[string]*http.Cookie{"refused": outsider, "approved": approved} {
		for _, side := range []struct{ head, base string }{{"REF", "main"}, {"main", "REF"}} {
			ask := func(ref string) (api, form, page string) {
				head, base := strings.ReplaceAll(side.head, "REF", ref), strings.ReplaceAll(side.base, "REF", ref)
				a := p.send(http.MethodPost, p.api("/pulls"), map[string]any{"title": "t", "head_branch": head, "base_branch": base}, cookie)
				f := p.post(p.path+"/pulls/new", url.Values{"title": {"t"}, "head_branch": {head}, "base_branch": {base}}, cookie)
				g := p.get(p.path+"/pulls/new?"+url.Values{"head": {head}, "base": {base}}.Encode(), cookie)
				return answer(a, ref), answer(f, ref), answer(g, ref)
			}
			hiddenAPI, hiddenForm, hiddenPage := ask(hiddenBranch)
			absentAPI, absentForm, absentPage := ask(absentBranch)
			for _, pair := range [][2]string{{hiddenAPI, absentAPI}, {hiddenForm, absentForm}, {hiddenPage, absentPage}} {
				if pair[0] != pair[1] {
					t.Errorf("%s, %v: hidden and missing differ:\n%s", who, side, firstDifference(pair[0], pair[1]))
				}
			}
			if refused := strings.Contains(hiddenAPI, "approved contributors can"); refused != (who == "refused") {
				t.Errorf("%s, %v: %s", who, side, hiddenAPI)
			}
		}
	}
}

func TestContributions_AnApprovedContributorCannotReopen(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("work", "main", p.strangerID)
	id, approved := p.outsider("a")
	p.approve(id)
	p.levels(model.ContributionApproved)
	number := p.openPull("work", "main", approved)
	pull := p.pull(number)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, pull.ID)

	for name, rr := range map[string]*httptest.ResponseRecorder{
		"API":     p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "open"}, approved),
		"in bulk": p.post(p.path+"/pulls/bulk", url.Values{"action": {"reopen"}, "ids": {strconv.FormatInt(pull.ID, 10)}}, approved),
	} {
		if rr.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, rr.Code, clip(rr.Body.String()))
		}
	}
	if got := p.pull(number); got.State != model.PRStateClosed {
		t.Errorf("the pull request is %s", got.State)
	}
	if strings.Contains(p.get(p.path+"/pulls/"+strconv.Itoa(number), approved).Body.String(), "Reopen") {
		t.Error("the page offers to reopen")
	}
}

func TestContributions_CommentingIsRefusedOnEveryPath(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	ctx := context.Background()
	testutil.Exec(t, p.db, `UPDATE repositories SET allow_discussions = true WHERE id = $1`, p.repo.ID)
	p.branch("work", "main", p.strangerID)
	_, outsider := p.outsider("x")
	approvedID, approved := p.outsider("a")
	p.approve(approvedID)
	openerID, opener := p.outsider("o")
	owner, name := p.repo.OwnerName, p.repo.Name

	pull := p.openPull("work", "main", opener)
	issue, err := p.svc.Issue.Create(ctx, owner, name, openerID, "Theirs", "", "public")
	if err != nil {
		t.Fatal(err)
	}
	categories, err := p.svc.Discussion.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.levels(model.ContributionEveryone)
	discussion, err := p.svc.Discussion.Create(ctx, owner, name, openerID, "x", categories[0].ID, "Theirs", "b")
	if err != nil {
		t.Fatal(err)
	}
	onIssue, err := p.svc.Comment.CreateForIssue(ctx, *p.repo, issue.ID, issue.Number, p.invitedID, "x", "first")
	if err != nil {
		t.Fatal(err)
	}
	onPull, err := p.svc.Comment.CreateForPull(ctx, *p.repo, p.pull(pull).ID, pull, p.invitedID, "x", "first")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := p.svc.Discussion.CreateReply(ctx, *discussion, p.invitedID, "x", "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	line := p.send(http.MethodPost, p.api("/pulls/%d/line_comments", pull), map[string]any{"path": "work.txt", "line": 1, "body": "first"}, p.invited)
	var thread struct {
		ThreadID int64 `json:"thread_id"`
	}
	if err := json.Unmarshal(line.Body.Bytes(), &thread); err != nil || thread.ThreadID == 0 {
		t.Fatalf("line comment: %d %s", line.Code, line.Body)
	}

	body := map[string]any{"body": "hello"}
	heart := url.Values{"emoji": {"heart"}}
	routes := map[string]func(who *http.Cookie) *httptest.ResponseRecorder{
		"issue comment": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/issues/%d/comments", issue.Number), body, who)
		},
		"pull request comment": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/pulls/%d/comments", pull), body, who)
		},
		"pull request reply": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/pulls/%d/comments", pull), map[string]any{"body": "hello", "parent_id": onPull.ID}, who)
		},
		"line comment": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/pulls/%d/line_comments", pull), map[string]any{"path": "work.txt", "line": 1, "body": "hello"}, who)
		},
		"line comment reply": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/pulls/%d/line_comments", pull), map[string]any{"thread_id": thread.ThreadID, "body": "hello"}, who)
		},
		"discussion reply": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.send(http.MethodPost, p.api("/discussions/%d/replies", discussion.Number), body, who)
		},
		"reaction on an issue comment": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.api("/comments/%d/reactions", onIssue.ID), heart, who)
		},
		"reaction on a pull request comment": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.api("/comments/%d/reactions", onPull.ID), heart, who)
		},
		"reaction on a discussion": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.api("/discussions/%d/reactions", discussion.Number), heart, who)
		},
		"reaction on a reply": func(who *http.Cookie) *httptest.ResponseRecorder {
			return p.post(p.api("/discussions/%d/replies/%d/reactions", discussion.Number, reply.ID), heart, who)
		},
	}
	everywhere := map[model.ContributionLevel]bool{model.ContributionEveryone: true, model.ContributionApproved: true, model.ContributionWriters: true}
	for route, send := range routes {
		verb := "comment"
		if strings.HasPrefix(route, "reaction") {
			verb = "react"
		}
		for _, who := range []struct {
			name   string
			cookie *http.Cookie
			passes map[model.ContributionLevel]bool
		}{
			{"an outsider", outsider, map[model.ContributionLevel]bool{model.ContributionEveryone: true}},
			{"an approved contributor", approved, map[model.ContributionLevel]bool{model.ContributionEveryone: true, model.ContributionApproved: true}},
			{"a writer", p.stranger, everywhere},
			{"the one who opened it", opener, everywhere},
		} {
			for level := range everywhere {
				p.levels(level)
				rr := send(who.cookie)
				if passed := rr.Code < 400; passed != who.passes[level] || !passed && (rr.Code != http.StatusForbidden || !strings.HasSuffix(apiMessage(rr), " can "+verb+" here.")) {
					t.Errorf("%s as %s at %s: %d %s", route, who.name, level, rr.Code, clip(rr.Body.String()))
				}
			}
		}
	}

	testutil.Exec(t, p.db, `UPDATE issues SET is_locked = true WHERE id = $1`, issue.ID)
	testutil.Exec(t, p.db, `UPDATE discussions SET is_locked = true WHERE id = $1`, discussion.ID)
	for _, route := range []string{"issue comment", "discussion reply"} {
		if rr := routes[route](opener); rr.Code != http.StatusForbidden {
			t.Errorf("%s by the one who opened it, locked: %d", route, rr.Code)
		}
	}
}

func TestContributions_AHiddenPullRequestIsNotFoundAndNeverRefused(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	first, err := p.svc.Comment.CreateForPull(context.Background(), *p.repo, p.pull(number).ID, number, p.invitedID, "x", "first")
	if err != nil {
		t.Fatal(err)
	}
	_, outsider := p.outsider("x")
	approvedID, approved := p.outsider("a")
	p.approve(approvedID)
	for _, level := range []model.ContributionLevel{model.ContributionApproved, model.ContributionWriters} {
		p.levels(level)
		for _, who := range []*http.Cookie{outsider, approved, p.stranger} {
			for route, rr := range map[string]*httptest.ResponseRecorder{
				"comment":      p.send(http.MethodPost, p.api("/pulls/%d/comments", number), map[string]any{"body": "b"}, who),
				"line comment": p.send(http.MethodPost, p.api("/pulls/%d/line_comments", number), map[string]any{"path": "a", "line": 1, "body": "b"}, who),
				"reaction":     p.post(p.api("/comments/%d/reactions", first.ID), url.Values{"emoji": {"heart"}}, who),
			} {
				if rr.Code != http.StatusNotFound {
					t.Errorf("%s at %s: %d %s", route, level, rr.Code, rr.Body)
				}
			}
		}
	}
}
