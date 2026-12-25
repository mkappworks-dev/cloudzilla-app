package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func reviewRequestActions(c *hookCatcher) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, p := range c.payloads("pull_request") {
		if a, _ := p["action"].(string); a == "review_requested" || a == "review_request_removed" {
			key := a
			if _, ok := p["requested_team"]; ok {
				key += ":team"
			}
			out[key] = p
		}
	}
	return out
}

func TestWebhookEvents_ReviewRequestedAndRemovedForAUser(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	pr, err := e.svcs.Pull.Create(context.Background(), e.r.owner.name, e.r.name, e.r.owner.id, "Feature", "", "feature", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	reviewer := seedSignedInUser(t, e.db)
	path := "/api/v1/repos" + e.r.path + "/pulls/" + itoa(pr.Number) + "/reviewers"

	for range 2 {
		if rr := postHTMXForm(e.h, path, e.r.owner.token, url.Values{"username": {reviewer.name}}); rr.Code != http.StatusNoContent {
			t.Fatalf("request = %d %s", rr.Code, rr.Body.String())
		}
	}
	eventually(t, "review_requested", func() bool { return len(reviewRequestActions(c)) == 1 })
	p := reviewRequestActions(c)["review_requested"]
	who, _ := p["requested_reviewer"].(map[string]any)
	pull, _ := p["pull_request"].(map[string]any)
	if who["id"] != float64(reviewer.id) || who["username"] != reviewer.name || pull["number"] != float64(pr.Number) || p["repository"] == nil {
		t.Errorf("review_requested payload = %v", p)
	}

	if rr := requestAPI(e.h, http.MethodDelete, path+"?username="+reviewer.name, e.r.owner.token); rr.Code != http.StatusNoContent {
		t.Fatalf("withdraw = %d %s", rr.Code, rr.Body.String())
	}
	eventually(t, "review_request_removed", func() bool { return len(reviewRequestActions(c)) == 2 })
	if who, _ := reviewRequestActions(c)["review_request_removed"]["requested_reviewer"].(map[string]any); who["username"] != reviewer.name {
		t.Errorf("review_request_removed payload = %v", reviewRequestActions(c)["review_request_removed"])
	}
	if n := len(c.payloads("pull_request")); n != 2 {
		t.Errorf("%d pull_request deliveries, want 2: a repeat request and a no-op withdraw send nothing", n)
	}
}

func TestWebhookEvents_ReviewRequestedAndRemovedForATeam(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	pr, err := e.svcs.Pull.Create(context.Background(), e.r.owner.name, e.r.name, e.r.owner.id, "Feature", "", "feature", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var orgID, teamID int64
	org := "org" + testutil.UniqueSuffix(t)
	if err := e.db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, org).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, orgID)
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, e.r.owner.id)
	testutil.Exec(t, e.db, `UPDATE repositories SET org_id = $1, owner_id = NULL, owner_name = $2 WHERE id = $3`, orgID, org, e.r.id)
	if err := e.db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Core Team', 'core') RETURNING id`, orgID).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'writer')`, teamID, e.r.id)
	path := "/api/v1/repos/" + org + "/" + e.r.name + "/pulls/" + itoa(pr.Number) + "/reviewers"

	if rr := postHTMXForm(e.h, path, e.r.owner.token, url.Values{"team": {"core"}}); rr.Code != http.StatusNoContent {
		t.Fatalf("request = %d %s", rr.Code, rr.Body.String())
	}
	eventually(t, "review_requested for the team", func() bool { return len(reviewRequestActions(c)) == 1 })
	team, _ := reviewRequestActions(c)["review_requested:team"]["requested_team"].(map[string]any)
	if team["id"] != float64(teamID) || team["slug"] != "core" || team["name"] != "Core Team" || team["org"] != org {
		t.Errorf("requested_team = %v", team)
	}

	if rr := requestAPI(e.h, http.MethodDelete, path+"?team=core", e.r.owner.token); rr.Code != http.StatusNoContent {
		t.Fatalf("withdraw = %d %s", rr.Code, rr.Body.String())
	}
	eventually(t, "review_request_removed for the team", func() bool { return len(reviewRequestActions(c)) == 2 })
	if team, _ := reviewRequestActions(c)["review_request_removed:team"]["requested_team"].(map[string]any); team["slug"] != "core" {
		t.Errorf("removed payload = %v", reviewRequestActions(c))
	}
}

func TestWebhookEvents_NewPullFormSendsOpenedBeforeReviewRequested(t *testing.T) {
	e := newCIPushEnvWith(t, func(c *config.Config) { c.Webhook.AllowLocalNetworks = true })
	var mu sync.Mutex
	var actions []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		a, _ := p["action"].(string)
		if a == "opened" {
			time.Sleep(150 * time.Millisecond)
		}
		mu.Lock()
		actions = append(actions, a)
		mu.Unlock()
	}))
	t.Cleanup(receiver.Close)
	if _, err := e.svcs.Webhook.Create(context.Background(), e.r.id, receiver.URL, "", "pull_request"); err != nil {
		t.Fatal(err)
	}
	reviewer := seedSignedInUser(t, e.db)
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'reader')`, reviewer.id, e.r.id)

	form := url.Values{"title": {"Feature"}, "head_branch": {"feature"}, "base_branch": {"main"}, "reviewers": {reviewer.name}}
	if rr := postHTMXForm(e.h, e.r.path+"/pulls/new", e.r.owner.token, form); rr.Code >= 400 {
		t.Fatalf("create = %d %s", rr.Code, rr.Body.String())
	}
	got := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), actions...) }
	eventually(t, "two pull_request deliveries", func() bool { return len(got()) == 2 })
	if a := got(); a[0] != "opened" || a[1] != "review_requested" {
		t.Errorf("deliveries arrived as %v, want opened then review_requested", a)
	}
}
