package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (c *hookCatcher) payloads(event string) []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []map[string]any
	for _, h := range c.hits {
		if h.event != event {
			continue
		}
		var p map[string]any
		_ = json.Unmarshal(h.body, &p)
		out = append(out, p)
	}
	return out
}

func newWebhookEventsEnv(t *testing.T) (*ciPushEnv, *hookCatcher) {
	t.Helper()
	e := newCIPushEnvWith(t, func(c *config.Config) { c.Webhook.AllowLocalNetworks = true })
	c := newHookCatcher(t)
	if _, err := e.svcs.Webhook.Create(context.Background(), e.r.id, c.srv.URL, "", "push,pull_request,issue_comment,create,delete,repository"); err != nil {
		t.Fatal(err)
	}
	return e, c
}

func TestWebhookEvents_PushCarriesBeforeCommitsAndOwner(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	pc := testutil.NewPushClient(t, e.r.git)
	one := pc.Commit(e.r.mainTip, map[string]string{"one.txt": "1"}, "first\n\nbody")
	two := pc.Commit(one, map[string]string{"two.txt": "2"}, "second")
	e.push(t, pc, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: two})

	eventually(t, "the push delivery", func() bool { return len(c.payloads("push")) == 1 })
	p := c.payloads("push")[0]
	commits, _ := p["commits"].([]any)
	repo, _ := p["repository"].(map[string]any)
	owner, _ := repo["owner"].(map[string]any)
	if p["before"] != e.r.mainTip.String() || p["after"] != two.String() || p["total_commits"] != float64(2) || len(commits) != 2 {
		t.Fatalf("push payload = %v", p)
	}
	if commits[0].(map[string]any)["id"] != one.String() || commits[1].(map[string]any)["message"] != "second" {
		t.Errorf("commits not oldest first: %v", commits)
	}
	if repo["full_name"] != e.r.path[1:] || owner["name"] != e.r.owner.name || owner["type"] != "User" {
		t.Errorf("repository = %v", repo)
	}
	if len(c.payloads("create")) != 0 {
		t.Errorf("an update of an existing branch sent create")
	}
}

func TestWebhookEvents_RefCreateDeleteAndSynchronize(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	ctx := context.Background()
	pr, err := e.svcs.Pull.Create(ctx, e.r.owner.name, e.r.name, e.r.owner.id, "Feature", "", "feature", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	pc := testutil.NewPushClient(t, e.r.git)
	tip := pc.Commit(e.r.featureTip, map[string]string{"more.txt": "x"}, "more")
	tagRef := plumbing.NewTagReferenceName("v1.0")
	e.push(t, pc,
		&packp.Command{Name: plumbing.NewBranchReferenceName("feature"), Old: e.r.featureTip, New: tip},
		&packp.Command{Name: plumbing.NewBranchReferenceName("topic"), Old: plumbing.ZeroHash, New: e.r.mainTip},
		&packp.Command{Name: tagRef, Old: plumbing.ZeroHash, New: e.r.mainTip},
	)
	eventually(t, "create and synchronize", func() bool {
		return len(c.payloads("create")) == 2 && len(c.payloads("pull_request")) == 1
	})
	sync := c.payloads("pull_request")[0]
	pull, _ := sync["pull_request"].(map[string]any)
	if sync["action"] != "synchronize" || sync["before"] != e.r.featureTip.String() || sync["after"] != tip.String() ||
		pull["number"] != float64(pr.Number) || pull["head_sha"] != tip.String() {
		t.Errorf("synchronize payload = %v", sync)
	}
	kinds := map[string]bool{}
	for _, p := range c.payloads("create") {
		kinds[p["ref_type"].(string)+":"+p["ref"].(string)] = p["sha"] == e.r.mainTip.String()
	}
	if !kinds["branch:topic"] || !kinds["tag:v1.0"] {
		t.Errorf("create events = %v", kinds)
	}

	e.push(t, pc, &packp.Command{Name: tagRef, Old: e.r.mainTip, New: plumbing.ZeroHash})
	eventually(t, "delete", func() bool { return len(c.payloads("delete")) == 1 })
	if d := c.payloads("delete")[0]; d["ref"] != "v1.0" || d["ref_type"] != "tag" || d["sha"] != e.r.mainTip.String() {
		t.Errorf("delete payload = %v", d)
	}
}

func TestWebhookEvents_CommentsRenameAndPing(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	ctx := context.Background()
	issue, err := e.svcs.Issue.Create(ctx, e.r.owner.name, e.r.name, e.r.owner.id, "Bug", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pr, err := e.svcs.Pull.Create(ctx, e.r.owner.name, e.r.name, e.r.owner.id, "Feature", "", "feature", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{"body":"`+body+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+e.r.owner.token)
		rr := httptest.NewRecorder()
		e.h.ServeHTTP(rr, req)
		if rr.Code != http.StatusCreated {
			t.Fatalf("POST %s = %d %s", path, rr.Code, rr.Body.String())
		}
	}
	post("/api/v1/repos"+e.r.path+"/issues/1/comments", "on the issue")
	post("/api/v1/repos"+e.r.path+"/pulls/"+itoa(pr.Number)+"/comments", "on the pull")
	eventually(t, "two issue_comment deliveries", func() bool { return len(c.payloads("issue_comment")) == 2 })
	for _, p := range c.payloads("issue_comment") {
		comment, _ := p["comment"].(map[string]any)
		switch comment["body"] {
		case "on the issue":
			if iss, _ := p["issue"].(map[string]any); iss == nil || iss["number"] != float64(issue.Number) || p["pull_request"] != nil {
				t.Errorf("issue comment payload = %v", p)
			}
		case "on the pull":
			if pull, _ := p["pull_request"].(map[string]any); pull == nil || pull["number"] != float64(pr.Number) || p["issue"] != nil {
				t.Errorf("pull comment payload = %v", p)
			}
		default:
			t.Errorf("unexpected comment %v", p)
		}
	}

	repo, err := e.svcs.Repo.GetByID(ctx, e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.Repo.RenameRepo(ctx, repo, e.r.owner.id, repo.Name+"-renamed"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the repository event", func() bool { return len(c.payloads("repository")) == 1 })
	p := c.payloads("repository")[0]
	from := p["changes"].(map[string]any)["repository"].(map[string]any)["name"].(map[string]any)["from"]
	if p["action"] != "renamed" || from != repo.Name || p["repository"].(map[string]any)["name"] != repo.Name+"-renamed" {
		t.Errorf("repository payload = %v", p)
	}

	hooks, err := e.svcs.Webhook.ListByRepo(ctx, e.r.id)
	if err != nil || len(hooks) != 1 {
		t.Fatalf("hooks = %v, %v", hooks, err)
	}
	e.svcs.Webhook.Ping(hooks[0], "repository", service.RepoPingScope(model.Repository{ID: e.r.id, Name: repo.Name}))
	if pings := c.payloads("ping"); len(pings) != 1 || pings[0]["hook_id"] != float64(hooks[0].ID) {
		t.Errorf("ping = %v", pings)
	}
}
