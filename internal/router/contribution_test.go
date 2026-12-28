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
					// One open pull request per branch pair, so the next one needs this out of the way.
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
