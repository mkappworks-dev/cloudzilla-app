package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (m *maintained) turn(on bool, who *http.Cookie) *httptest.ResponseRecorder {
	return m.send(http.MethodPatch, m.api("/pulls/%d", m.number), map[string]any{"allow_maintainer_edits": on}, who)
}

// seen is what the API tells who about the pull request: its head repository, and the switch or "" for none.
func (m *maintained) seen(who *http.Cookie) (headRepo, edits string) {
	m.t.Helper()
	rr := m.get(m.api("/pulls/%d", m.number), who)
	var pr struct {
		HeadRepo string `json:"head_repo"`
		Edits    *bool  `json:"allow_maintainer_edits"`
	}
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &pr) != nil {
		m.t.Fatalf("read: %d %s", rr.Code, rr.Body)
	}
	if pr.Edits != nil {
		edits = strconv.FormatBool(*pr.Edits)
	}
	return pr.HeadRepo, edits
}

func (m *maintained) page(who *http.Cookie) string {
	m.t.Helper()
	rr := m.get(m.path+"/pulls/"+strconv.Itoa(m.number), who)
	if rr.Code != http.StatusOK {
		m.t.Fatalf("the page: %d", rr.Code)
	}
	return rr.Body.String()
}

func TestMaintainerSwitch_APIAndPage(t *testing.T) {
	testutil.Parallel(t)
	m := newMaintained(t, true)
	fork := m.fork.repo.OwnerName + "/" + m.fork.repo.Name
	_, reader := m.outsider("r")
	expect := func(name string, who *http.Cookie, wantRepo, wantEdits, onPage string) {
		t.Helper()
		if repo, edits := m.seen(who); repo != wantRepo || edits != wantEdits {
			t.Errorf("%s reads %q, %q", name, repo, edits)
		}
		body := m.page(who)
		if onPage != "" && !strings.Contains(body, onPage) {
			t.Errorf("%s's page lacks %q", name, onPage)
		}
		if onPage == "" && strings.Contains(body, "aintainers") {
			t.Errorf("%s's page tells about the switch", name)
		}
		if wantRepo == "" && strings.Contains(body, fork) {
			t.Errorf("%s's page names the private fork", name)
		}
	}

	expect("the author", m.author, fork, "false", "Allow edits by maintainers")
	expect("a maintainer", m.stranger, "", "false", "Maintainers can't edit")
	expect("a reader", reader, "", "", "")

	for who, c := range map[string]*http.Cookie{"a maintainer": m.stranger, "the base's owner": m.owner, "a reader": reader} {
		if rr := m.turn(true, c); rr.Code != http.StatusForbidden {
			t.Errorf("%s turned it on: %d %s", who, rr.Code, rr.Body)
		}
	}
	if rr := m.send(http.MethodPatch, m.api("/pulls/%d", m.number), map[string]any{"allow_maintainer_edits": true, "state": "closed"}, m.author); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("with another field: %d %s", rr.Code, rr.Body)
	}
	if rr := m.send(http.MethodPatch, m.api("/pulls/%d", m.number), map[string]any{"state": "closed"}, m.author); rr.Code != http.StatusForbidden {
		t.Errorf("the author closed it: %d", rr.Code)
	}
	if rr := m.turn(true, m.author); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"allow_maintainer_edits":true`) {
		t.Fatalf("turn on: %d %s", rr.Code, rr.Body)
	}

	expect("the author", m.author, fork, "true", "Allow edits by maintainers")
	expect("a maintainer", m.stranger, fork, "true", "You can push to")
	expect("a reader", reader, "", "", "")
	if strings.Contains(m.page(m.stranger), `href="/`+fork) {
		t.Error("the page links to a fork the maintainer can't read")
	}

	if rr := m.turn(false, m.stranger); rr.Code != http.StatusForbidden {
		t.Errorf("a maintainer turned it off: %d", rr.Code)
	}
	if rr := m.turn(false, m.author); rr.Code != http.StatusOK {
		t.Errorf("turn off: %d %s", rr.Code, rr.Body)
	}
	expect("a maintainer", m.stranger, "", "false", "Maintainers can't edit")
}

func TestMaintainerSwitch_TokenScopes(t *testing.T) {
	m := newMaintained(t, false)
	patch := func(scope string, on bool) int {
		token, _, err := m.svc.AccessToken.Create(t.Context(), m.authorID, service.NewToken{Name: scope, Scopes: []string{scope}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPatch, m.api("/pulls/%d", m.number), strings.NewReader(`{"allow_maintainer_edits":`+strconv.FormatBool(on)+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(m.h, req).Code
	}
	if got := patch(model.ScopePullsWrite, true); got != http.StatusForbidden {
		t.Errorf("pulls:write turned it on: %d", got)
	}
	if got := patch(model.ScopeRepoWrite, true); got != http.StatusOK {
		t.Errorf("repo:write: %d", got)
	}
	if got := patch(model.ScopePullsWrite, false); got != http.StatusOK {
		t.Errorf("pulls:write turns it off: %d", got)
	}
}

func TestMaintainerSwitch_OnANewPullRequest(t *testing.T) {
	m := newMaintained(t, true)
	fork := m.fork.repo.OwnerName + "/" + m.fork.repo.Name
	m.put(m.fork, "main", "ahead.txt", "x\n")
	open := func(head, repo string, who *http.Cookie) *httptest.ResponseRecorder {
		return m.send(http.MethodPost, m.api("/pulls"), map[string]any{"title": "T", "head_branch": head, "base_branch": "main", "head_repo": repo, "allow_maintainer_edits": true}, who)
	}
	pulls := func() int { return m.scan(`SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, m.repo.ID) }
	before := pulls()
	m.branch("local", "main", m.strangerID)
	for name, tc := range map[string]struct {
		rr   *httptest.ResponseRecorder
		want int
	}{
		"the fork's default branch": {open("main", fork, m.author), http.StatusUnprocessableEntity},
		"a branch of the base":      {open("local", "", m.stranger), http.StatusUnprocessableEntity},
		"somebody else's fork":      {open("unshared", fork, m.stranger), http.StatusForbidden},
	} {
		if tc.rr.Code != tc.want {
			t.Errorf("%s: %d %s", name, tc.rr.Code, tc.rr.Body)
		}
	}
	if pulls() != before {
		t.Error("a refusal opened a pull request")
	}
	if rr := open("unshared", fork, m.author); rr.Code != http.StatusCreated || !strings.Contains(rr.Body.String(), `"allow_maintainer_edits":true`) {
		t.Errorf("open: %d %s", rr.Code, rr.Body)
	}

	form := m.path + "/pulls/new?head_repo=" + url.QueryEscape(fork) + "&head="
	body := m.get(form+"topic", m.author).Body.String()
	if !strings.Contains(body, `name="allow_maintainer_edits"`) || !strings.Contains(body, "Your fork is private") {
		t.Error("the form doesn't offer the switch")
	}
	if body := m.get(form+"main", m.author).Body.String(); strings.Contains(body, `name="allow_maintainer_edits"`) || !strings.Contains(body, "default branch.") {
		t.Error("the form offers the switch for the fork's default branch")
	}
	if body := m.get(m.path+"/pulls/new?head=local", m.stranger).Body.String(); strings.Contains(body, "edits by maintainers") {
		t.Error("the form offers the switch for a branch of the base")
	}

	m.fork.branch("third", "main", m.authorID)
	rr := m.form(m.path+"/pulls/new", m.author, url.Values{"title": {"Third"}, "head_repo": {fork}, "head_branch": {"third"}, "base_branch": {"main"}, "allow_maintainer_edits": {"true"}})
	if rr.Code != http.StatusSeeOther || m.scan(`SELECT COUNT(*) FROM pull_requests WHERE head_branch = 'third' AND repo_id = $1 AND maintainer_edits_by = $2`, m.repo.ID, m.authorID) != 1 {
		t.Errorf("the form: %d", rr.Code)
	}
}

func TestMaintainerSwitch_MergeBox(t *testing.T) {
	m := newMaintained(t, false)
	m.put(m.privateRepo, "main", "both.txt", "from base\n")
	if body := m.page(m.stranger); !strings.Contains(body, "update it there") || strings.Contains(body, "/update-branch") {
		t.Error("the merge box offers to update a fork's branch without the switch")
	}
	m.allow()
	if body := m.page(m.stranger); strings.Contains(body, "update it there") || !strings.Contains(body, "/update-branch") {
		t.Error("the merge box doesn't offer to update the branch")
	}
	m.pushed("both.txt", "from head\n")
	if body := m.page(m.stranger); !strings.Contains(body, "/resolve-conflicts") || strings.Contains(body, "update it there") {
		t.Error("the merge box doesn't offer to resolve the conflicts")
	}
	if rr := m.turn(false, m.author); rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	if body := m.page(m.stranger); strings.Contains(body, "/resolve-conflicts") || !strings.Contains(body, "allow edits by maintainers, so the conflicts") {
		t.Error("the merge box offers to resolve conflicts in a fork without the switch")
	}
}
