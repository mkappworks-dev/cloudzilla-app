package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type queueAnswer struct {
	Branch  string
	Enabled bool
	Entries []struct {
		Place         int
		Private       bool
		State         string
		MergeStrategy string `json:"merge_strategy"`
		AddedBy       string `json:"added_by"`
		CommitSHA     string `json:"commit_sha"`
		Pulls         []struct {
			Number int
			Title  string
		}
		Checks *struct{ Total, Passed int }
	}
}

func (p *privateRepo) bearer(method, path, token, body string) (int, string) {
	p.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := serve(p.h, req)
	testutil.WaitForBackground(p.t)
	return rr.Code, rr.Body.String()
}

func TestMergeQueueAPI(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{})
	p := r.privateRepo
	r.stranger.commit("feature", "origin/main", "feature.txt")
	r.stranger.git("push", "-q", "origin", "feature")
	sha := r.stranger.git("rev-parse", "feature")
	n := p.openPull("feature", "main", p.stranger)
	r.stranger.git("fetch", "-q")
	r.stranger.commit("more", "origin/main", "more.txt")
	r.stranger.git("push", "-q", "origin", "more:main")
	testutil.WaitForBackground(t)
	queue := p.api("/pulls/%d/queue", n)

	repoTok := grantOAuthToken(t, p.svc, p.strangerID, model.ScopeRepoRead, model.ScopeRepoWrite)
	pullsTok := grantOAuthToken(t, p.svc, p.strangerID, model.ScopePullsWrite)
	if code, body := p.bearer(http.MethodPost, queue, repoTok, `{}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "has no merge queue") {
		t.Errorf("without a queue: %d %s", code, body)
	}
	testutil.Exec(t, p.db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, 'main', '{ci}', TRUE)`, p.repo.ID)
	p.want(p.send(http.MethodPost, p.api("/statuses/%s", sha), map[string]any{"state": "success", "context": "ci"}, p.stranger), http.StatusCreated, "status")

	read := func() (got queueAnswer) {
		t.Helper()
		rr := p.get(p.api("/queue"), nil)
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("queue = %d %s", rr.Code, rr.Body)
		}
		return got
	}
	if got := read(); !got.Enabled || got.Branch != "main" || got.Entries == nil || len(got.Entries) != 0 {
		t.Errorf("an empty queue = %+v", got)
	}

	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		if code, body := p.bearer(method, queue, pullsTok, `{}`); code != http.StatusForbidden {
			t.Errorf("%s with pulls:write = %d %s", method, code, body)
		}
	}
	if code, _ := p.bearer(http.MethodPost, queue, repoTok, `{"publish_private":true}`); code != http.StatusForbidden {
		t.Errorf("an app publishes: %d", code)
	}
	if code, body := p.bearer(http.MethodPost, queue, repoTok, `{"merge_strategy":"ff"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "fast-forward") {
		t.Errorf("ff: %d %s", code, body)
	}
	if code, body := p.bearer(http.MethodPatch, p.api("/pulls/%d", n), repoTok, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, queue) {
		t.Errorf("a direct merge: %d %s", code, body)
	}

	job := jobgrant.With(t.Context(), jobgrant.Grant{RepoID: p.repo.ID, BotID: p.strangerID, RepoReadable: true, Permissions: jobgrant.All(jobgrant.Write)}, jobgrant.AccessWrite)
	if _, err := p.svc.MergeQueue.Add(job, p.repo, p.pull(n), service.QueueAsk{Strategy: "squash", Actor: service.CloseActor{UserID: p.strangerID}, Publish: service.PublishAnswer(true)}); err == nil ||
		!strings.Contains(err.Error(), "workflow token") {
		t.Errorf("a Workflow token: %v", err)
	}

	if code, body := p.bearer(http.MethodPost, queue, repoTok, `{"merge_title":"Add it"}`); code != http.StatusCreated || !strings.Contains(body, `"branch":"main"`) || !strings.Contains(body, `"merge_strategy":"merge"`) {
		t.Fatalf("add: %d %s", code, body)
	}
	got := read()
	if len(got.Entries) != 1 {
		t.Fatalf("queue = %+v", got)
	}
	if e := got.Entries[0]; e.Place != 1 || e.Private || e.State != "testing" || e.CommitSHA == "" || e.AddedBy != p.username(p.strangerID) || len(e.Pulls) != 1 || e.Pulls[0].Number != n ||
		e.Pulls[0].Title == "" || e.Checks == nil || e.Checks.Total != 1 {
		t.Errorf("entry = %+v", e)
	}
	if code, body := p.bearer(http.MethodPost, queue, repoTok, `{}`); code != http.StatusUnprocessableEntity {
		t.Errorf("add twice: %d %s", code, body)
	}
	if code, body := p.bearer(http.MethodDelete, queue, repoTok, ``); code != http.StatusNoContent {
		t.Errorf("remove: %d %s", code, body)
	}
	if got := read(); len(got.Entries) != 0 {
		t.Errorf("after the removal = %+v", got)
	}
	p.want(p.get(p.api("/queue")+"?"+url.Values{"branch": {"nowhere"}}.Encode(), nil), http.StatusNotFound, "a branch that isn't there")
	p.want(p.get(p.api("/queue")+"?"+url.Values{"branch": {hiddenBranch}}.Encode(), nil), http.StatusNotFound, "a private branch")
}
