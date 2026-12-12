package handler_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// sideEffects is what a state change leaves behind for one item, with the volatile fields left out.
type sideEffects struct {
	Webhooks      []string
	Notifications []string
	Activity      []string
	Timeline      []string
}

type parityEnv struct {
	db                *sql.DB
	srv               *httptest.Server
	svc               *service.Services
	hooks             *hookCatcher
	repo              *model.Repository
	authorID, actorID int64
	actor             service.BulkActor
	token             string
	owner, repoName   string
}

func newParityEnv(t *testing.T) *parityEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	e := &parityEnv{db: db, owner: "testuser_" + sfx, repoName: "testrepo_" + sfx}
	e.authorID = testutil.SeedUser(t, db, sfx)
	e.actorID = testutil.SeedUser(t, db, sfx+"_actor")
	repoID := testutil.SeedRepo(t, db, e.authorID, e.owner, sfx)
	testutil.Exec(t, db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, e.actorID, repoID)
	var err error
	if e.repo, err = store.NewRepoStore(db).GetByID(t.Context(), repoID); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Auth:    config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:     config.GitConfig{ReposRoot: t.TempDir()},
		Webhook: config.WebhookConfig{AllowLocalNetworks: true},
	}
	e.svc = service.New(store.New(db), cfg)
	h := handler.New(e.svc, cfg)
	r := chi.NewRouter()
	r.Patch("/api/repos/{owner}/{repo}/issues/{number}", h.UpdateIssue)
	r.Patch("/api/repos/{owner}/{repo}/pulls/{number}", h.UpdatePull)
	unauthorized := func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) }
	e.srv = httptest.NewServer(middleware.Auth(testJWTSecret, testCookieName, nil, nil, unauthorized)(r))
	t.Cleanup(e.srv.Close)

	e.hooks = newHookCatcher(t)
	if _, err := e.svc.Webhook.Create(t.Context(), repoID, e.hooks.srv.URL, "", "issues,pull_request"); err != nil {
		t.Fatal(err)
	}
	e.token = makeIssueJWT(t, e.actorID, e.owner+"_actor")
	e.actor = service.BulkActor{UserID: e.actorID, Username: e.owner + "_actor"}
	return e
}

func (e *parityEnv) seedIssue(t *testing.T) *model.Issue {
	t.Helper()
	i := &model.Issue{RepoID: e.repo.ID, AuthorID: e.authorID, Title: "parity", State: model.IssueStateOpen, Visibility: "public"}
	if err := store.NewIssueStore(e.db).Create(context.Background(), i); err != nil {
		t.Fatal(err)
	}
	return i
}

func (e *parityEnv) seedPull(t *testing.T) *model.PullRequest {
	t.Helper()
	p := &model.PullRequest{RepoID: e.repo.ID, AuthorID: e.authorID, Title: "parity", State: model.PRStateOpen, HeadBranch: "feature", BaseBranch: "main"}
	if err := store.NewPullStore(e.db).Create(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *parityEnv) single(t *testing.T, kind string, number int, state string) {
	t.Helper()
	sendAs(t, e.srv, e.token, http.MethodPatch, fmt.Sprintf("%s/api/repos/%s/%s/%s/%d", e.srv.URL, e.owner, e.repoName, kind, number), `{"state":"`+state+`"}`)
}

func (e *parityEnv) bulk(t *testing.T, kind service.BulkKind, action service.BulkAction, id int64) {
	t.Helper()
	res, err := e.svc.Bulk.Apply(t.Context(), e.repo, e.actor, service.BulkRequest{Kind: kind, Action: action, IDs: []int64{id}})
	if err != nil || res.Updated != 1 {
		t.Fatalf("bulk %s: updated=%d err=%v items=%+v", action, res.Updated, err, res.Items)
	}
}

// collect waits until the item has the expected rows of every kind, then returns them with the volatile fields dropped.
func (e *parityEnv) collect(t *testing.T, pullID int64, number int, wantWebhooks, wantNotifs, wantActivity, wantTimeline int) sideEffects {
	t.Helper()
	var got sideEffects
	eventually(t, fmt.Sprintf("side effects of #%d", number), func() bool {
		got = sideEffects{}
		for _, h := range e.hooks.all() {
			var p map[string]any
			_ = json.Unmarshal(h.body, &p)
			key := "issue"
			if pullID != 0 {
				key = "pull_request"
			}
			item, _ := p[key].(map[string]any)
			if n, _ := item["number"].(float64); int(n) == number {
				got.Webhooks = append(got.Webhooks, fmt.Sprintf("%s:%v:%s", h.event, p["action"], item["state"]))
			}
		}
		notifs, err := store.NewNotificationStore(e.db).ListByUser(context.Background(), e.authorID)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range notifs {
			if n.RepoID == e.repo.ID && int(n.SubjectID) == number && (pullID != 0) == strings.HasPrefix(string(n.Type), "pr_") {
				got.Notifications = append(got.Notifications, string(n.Type))
			}
		}
		rows, err := e.db.Query(`SELECT event_type FROM events WHERE repo_id = $1 AND payload->>'number' = $2 AND event_type LIKE $3`, e.repo.ID, fmt.Sprint(number), map[bool]string{false: "issue_%", true: "pr_%"}[pullID != 0])
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			got.Activity = append(got.Activity, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
		if pullID != 0 {
			evs, err := e.svc.PullEvent.ListByPull(context.Background(), pullID)
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range evs {
				got.Timeline = append(got.Timeline, ev.Type)
			}
		}
		for _, s := range [][]string{got.Webhooks, got.Notifications, got.Activity, got.Timeline} {
			sort.Strings(s)
		}
		return len(got.Webhooks) == wantWebhooks && len(got.Notifications) == wantNotifs && len(got.Activity) == wantActivity && len(got.Timeline) == wantTimeline
	})
	return got
}

func TestBulkStateChange_LeavesTheSameSideEffectsAsTheSingleItemRoute(t *testing.T) {
	e := newParityEnv(t)

	t.Run("issues", func(t *testing.T) {
		single, bulk := e.seedIssue(t), e.seedIssue(t)
		e.single(t, "issues", single.Number, "closed")
		e.bulk(t, service.BulkIssues, service.BulkClose, bulk.ID)
		e.single(t, "issues", single.Number, "open")
		e.bulk(t, service.BulkIssues, service.BulkReopen, bulk.ID)

		a := e.collect(t, 0, single.Number, 2, 2, 1, 0)
		b := e.collect(t, 0, bulk.Number, 2, 2, 1, 0)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("bulk = %+v, single = %+v", b, a)
		}
	})

	t.Run("pulls", func(t *testing.T) {
		single, bulk := e.seedPull(t), e.seedPull(t)
		e.single(t, "pulls", single.Number, "closed")
		e.bulk(t, service.BulkPulls, service.BulkClose, bulk.ID)
		e.single(t, "pulls", single.Number, "open")
		e.bulk(t, service.BulkPulls, service.BulkReopen, bulk.ID)

		// A reopen notifies nobody: there is no reopened notification type for pull requests.
		a := e.collect(t, single.ID, single.Number, 2, 1, 1, 2)
		b := e.collect(t, bulk.ID, bulk.Number, 2, 1, 1, 2)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("bulk = %+v, single = %+v", b, a)
		}
	})
}
