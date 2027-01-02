package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	promtestutil "github.com/prometheus/client_golang/prometheus/testutil"
)

type webhookFixture struct {
	store  *store.WebhookStore
	repoID int64
	url    string
	hits   *atomic.Int32
}

func newWebhookFixture(t *testing.T, status int) webhookFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	// RetryPending sees every test's due rows, and a later server may reuse this port, so count only this test's path
	// and leave no retry behind.
	path := "/hook-" + suffix
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path {
			hits.Add(1)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		testutil.Exec(t, db, `UPDATE webhook_deliveries SET next_retry_at = NULL
			WHERE webhook_id IN (SELECT id FROM webhooks WHERE repo_id = $1)`, repoID)
	})
	return webhookFixture{store: store.NewWebhookStore(db), repoID: repoID, url: srv.URL + path, hits: &hits}
}

func (f webhookFixture) pendingDelivery(t *testing.T) model.WebhookDelivery {
	t.Helper()
	ctx := context.Background()
	wh := &model.Webhook{RepoID: f.repoID, URL: f.url, Events: "push", Active: true}
	if err := f.store.Create(ctx, wh); err != nil {
		t.Fatalf("create webhook: %v", err)
	}
	d := &model.WebhookDelivery{WebhookID: wh.ID, Event: "push", Payload: `{}`, ResponseCode: 500}
	if err := f.store.LogDelivery(ctx, d); err != nil {
		t.Fatalf("log delivery: %v", err)
	}
	due := time.Now().Add(-time.Minute)
	if err := f.store.UpdateDeliveryRetry(ctx, d.ID, &due, 1, 500, ""); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	return *d
}

func (f webhookFixture) waitForAttempt(t *testing.T, id int64, attempt int) *model.WebhookDelivery {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, err := f.store.GetDeliveryByID(context.Background(), id)
		if err != nil {
			t.Fatalf("get delivery: %v", err)
		}
		if d.AttemptCount >= attempt {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("delivery %d still at attempt %d", id, d.AttemptCount)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertRefused(t *testing.T, f webhookFixture, d *model.WebhookDelivery) {
	t.Helper()
	if d.Error != "127.0.0.1 resolves to a private network address" {
		t.Errorf("error = %q, want the private-network refusal", d.Error)
	}
	if d.NextRetryAt != nil {
		t.Errorf("a refused delivery was rescheduled for %v", d.NextRetryAt)
	}
	if f.hits.Load() != 0 {
		t.Errorf("private server was reached %d times", f.hits.Load())
	}
}

func TestWebhookRetryPending_RefusesPrivateTarget(t *testing.T) {
	f := newWebhookFixture(t, http.StatusOK)
	d := f.pendingDelivery(t)
	svc := service.NewWebhookService(f.store, config.WebhookConfig{})

	if err := svc.RetryPending(context.Background()); err != nil {
		t.Fatalf("RetryPending: %v", err)
	}
	got, err := f.store.GetDeliveryByID(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("get delivery: %v", err)
	}
	if got.AttemptCount != 2 {
		t.Errorf("attempt_count = %d, want 2", got.AttemptCount)
	}
	assertRefused(t, f, got)
}

func TestWebhookRedeliver_RefusesPrivateTarget(t *testing.T) {
	f := newWebhookFixture(t, http.StatusOK)
	d := f.pendingDelivery(t)
	svc := service.NewWebhookService(f.store, config.WebhookConfig{})

	if err := svc.RedeliverByID(context.Background(), d.ID, f.repoID); err != nil {
		t.Fatalf("RedeliverByID: %v", err)
	}
	assertRefused(t, f, f.waitForAttempt(t, d.ID, 2))
}

func TestWebhookRetryPending_AllowLocalNetworks(t *testing.T) {
	f := newWebhookFixture(t, http.StatusOK)
	d := f.pendingDelivery(t)
	svc := service.NewWebhookService(f.store, config.WebhookConfig{AllowLocalNetworks: true})
	retried := metrics.WebhookDeliveries.WithLabelValues("retry", "success")
	before := promtestutil.ToFloat64(retried)

	if err := svc.RetryPending(context.Background()); err != nil {
		t.Fatalf("RetryPending: %v", err)
	}
	if delta := promtestutil.ToFloat64(retried) - before; delta < 1 {
		t.Errorf("webhook_deliveries_total{retry,success} delta = %v, want at least 1", delta)
	}
	if due := promtestutil.ToFloat64(metrics.WebhookRetriesDue); due < 1 {
		t.Errorf("webhook_retries_due = %v, want at least 1", due)
	}
	got, err := f.store.GetDeliveryByID(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("get delivery: %v", err)
	}
	if got.ResponseCode != http.StatusOK || got.Error != "" || got.NextRetryAt != nil {
		t.Errorf("delivery = code %d, error %q, next retry %v; want a cleared 200", got.ResponseCode, got.Error, got.NextRetryAt)
	}
	if f.hits.Load() != 1 {
		t.Errorf("server hits = %d, want 1", f.hits.Load())
	}
}

// Stays in this package: RetryPending takes every test's due rows, and packages run at the same time on one database.
func TestWebhookRetryPending_DropsWhatIsPrivateOrGone(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newWebhookFixture(t, http.StatusOK)
	authorID := testutil.SeedUser(t, db, "a"+testutil.UniqueSuffix(t))
	id := func(query string, args ...any) (id int64) {
		t.Helper()
		if err := db.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	issueID := id(`INSERT INTO issues (repo_id, number, author_id, title, visibility) VALUES ($1, 1, $2, 'hush', 'private') RETURNING id`, f.repoID, authorID)
	listID := id(`INSERT INTO invite_lists (repo_id) VALUES ($1) RETURNING id`, f.repoID)
	pullID := id(`INSERT INTO pull_requests (repo_id, number, author_id, title, head_branch, head_list_id) VALUES ($1, 2, $2, 'hush', 'hush', $3) RETURNING id`,
		f.repoID, authorID, listID)
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM pull_requests WHERE id = $1`, pullID)
		testutil.Exec(t, db, `DELETE FROM issues WHERE id = $1`, issueID)
	})
	waiting := map[string]int64{}
	for name, payload := range map[string]string{
		"a private issue":             fmt.Sprintf(`{"issue":{"id":%d}}`, issueID),
		"an issue that is gone":       `{"issue":{"id":999999999}}`,
		"a private pull request":      fmt.Sprintf(`{"pull_request":{"id":%d}}`, pullID),
		"a pull request that is gone": `{"pull_request":{"id":999999999}}`,
	} {
		d := f.pendingDelivery(t)
		testutil.Exec(t, db, `UPDATE webhook_deliveries SET payload = $2 WHERE id = $1`, d.ID, payload)
		waiting[name] = d.ID
	}

	svc := service.NewWebhookService(f.store, config.WebhookConfig{AllowLocalNetworks: true})
	if err := svc.RetryPending(context.Background()); err != nil {
		t.Fatalf("RetryPending: %v", err)
	}
	for name, deliveryID := range waiting {
		got, err := f.store.GetDeliveryByID(context.Background(), deliveryID)
		if err != nil {
			t.Fatal(err)
		}
		if got.AttemptCount != 1 || got.NextRetryAt != nil {
			t.Errorf("%s: attempt %d, next retry %v; want it dropped after the first attempt", name, got.AttemptCount, got.NextRetryAt)
		}
	}
	if n := f.hits.Load(); n != 0 {
		t.Errorf("%d deliveries sent, want 0", n)
	}
}

func TestWebhookStored_FollowsTheBranch(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newWebhookFixture(t, http.StatusOK)
	ctx := context.Background()
	id := func(q string, args ...any) (id int64) {
		t.Helper()
		if err := db.QueryRow(q, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	run := func(number int, ref string, list any) int64 {
		return id(`INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, status, list_id)
			VALUES ($1, $2, 'ci.yml', 'ci', '', 'push', $3, 'abc', 'success', $4) RETURNING id`, f.repoID, number, ref, list)
	}
	listID := id(`INSERT INTO invite_lists (repo_id) VALUES ($1) RETURNING id`, f.repoID)
	testutil.Exec(t, db, `INSERT INTO private_branches (repo_id, name, list_id, deleted_at) VALUES
		($1, 'quiet', $2, NULL), ($1, 'quiet-then-gone', $2, NOW() - INTERVAL '1 minute'), ($1, 'name-reused', $2, NOW() - INTERVAL '1 hour')`, f.repoID, listID)
	repo := fmt.Sprintf(`"repository":{"id":%d}`, f.repoID)
	runs := fmt.Sprintf(`{"workflow_run":{"id":%%d,"head_branch":%%q},%s}`, repo)

	svc := service.NewWebhookService(f.store, config.WebhookConfig{AllowLocalNetworks: true})
	var visible int32
	for _, tc := range []struct {
		name, payload string
		sent          bool
	}{
		{"a push", `{"ref":"refs/heads/quiet",` + repo + `}`, false},
		{"a new branch", `{"ref":"quiet","ref_type":"branch",` + repo + `}`, false},
		{"a branch deleted while private", `{"ref":"refs/heads/quiet-then-gone",` + repo + `}`, false},
		{"a Run on a list", fmt.Sprintf(runs, run(1, "refs/heads/other", listID), "other"), false},
		{"a Run of the branch", fmt.Sprintf(runs, run(2, "refs/heads/quiet", nil), "quiet"), false},
		{"a Run that is gone", fmt.Sprintf(runs, 999999999, "main"), false},
		{"a visible branch", `{"ref":"refs/heads/main",` + repo + `}`, true},
		{"a tag with the name", `{"ref":"quiet","ref_type":"tag",` + repo + `}`, true},
		{"a later branch with the name", `{"ref":"refs/heads/name-reused",` + repo + `}`, true},
		{"a visible Run", fmt.Sprintf(runs, run(3, "refs/heads/main", nil), "main"), true},
	} {
		d := f.pendingDelivery(t)
		testutil.Exec(t, db, `UPDATE webhook_deliveries SET payload = $2, queued_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, d.ID, tc.payload)
		if err := svc.RetryPending(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := f.store.GetDeliveryByID(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if sent := got.AttemptCount == 2; sent != tc.sent || got.NextRetryAt != nil {
			t.Errorf("%s: retry sent = %v, next %v", tc.name, sent, got.NextRetryAt)
		}
		if err := svc.RedeliverByID(ctx, d.ID, f.repoID); tc.sent != (err == nil) || !tc.sent && !errors.Is(err, service.ErrHiddenDelivery) {
			t.Errorf("%s: redelivery = %v", tc.name, err)
		}
		if tc.sent {
			f.waitForAttempt(t, d.ID, 3)
			visible += 2
		}
	}
	if n := f.hits.Load(); n != visible {
		t.Errorf("%d deliveries sent, want %d", n, visible)
	}

	svc.Dispatch(f.repoID, "push", map[string]any{"ref": "refs/heads/main"})
	var stored int
	for deadline := time.Now().Add(5 * time.Second); stored == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
			WHERE w.repo_id = $1 AND d.queued_at <= d.delivered_at AND d.queued_at > NOW() - INTERVAL '1 minute'`, f.repoID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
	}
	if stored == 0 {
		t.Error("no delivery says when its event happened")
	}
}

func TestWebhookDeleted_IsSentOnlyForWhatWasVisible(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newWebhookFixture(t, http.StatusOK)
	testutil.Exec(t, db, `INSERT INTO deleted_conversations (repo_id, kind, number, was_hidden)
		VALUES ($1, 'issue', 1, FALSE), ($1, 'issue', 2, TRUE), ($1, 'pull', 3, FALSE), ($1, 'pull', 4, TRUE)`, f.repoID)
	ctx := context.Background()
	svc := service.NewWebhookService(f.store, config.WebhookConfig{AllowLocalNetworks: true})
	hook, err := svc.Create(ctx, f.repoID, f.url, "", "issues,pull_request")
	if err != nil {
		t.Fatal(err)
	}
	type gone struct {
		kind    string
		number  int
		visible bool
	}
	items := []gone{
		{model.ThreadKindIssue, 1, true}, {model.ThreadKindIssue, 2, false}, {model.ThreadKindIssue, 5, false},
		{model.ThreadKindPull, 3, true}, {model.ThreadKindPull, 4, false}, {model.ThreadKindPull, 1, false},
	}

	for _, g := range items {
		svc.DispatchDeleted(model.Repository{ID: f.repoID}, model.DeletableConversation{ID: 999999999, Kind: g.kind, Number: g.number})
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.hits.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.WaitForBackground(t)
	if n := f.hits.Load(); n != 2 {
		t.Fatalf("first attempts sent = %d, want 2", n)
	}

	stored := map[gone]int64{}
	for _, g := range items {
		key := map[string]string{model.ThreadKindIssue: "issue", model.ThreadKindPull: "pull_request"}[g.kind]
		d := &model.WebhookDelivery{WebhookID: hook.ID, Event: "issues", ResponseCode: 500,
			Payload: fmt.Sprintf(`{"action":"deleted",%q:{"id":999999999,"number":%d},"repository":{"id":%d}}`, key, g.number, f.repoID)}
		if err := f.store.LogDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
		due := time.Now().Add(-time.Minute)
		if err := f.store.UpdateDeliveryRetry(ctx, d.ID, &due, 1, 500, ""); err != nil {
			t.Fatal(err)
		}
		stored[g] = d.ID
	}
	if err := svc.RetryPending(ctx); err != nil {
		t.Fatal(err)
	}
	for g, id := range stored {
		d, err := f.store.GetDeliveryByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sent := d.AttemptCount == 2 && d.ResponseCode == http.StatusOK; sent != g.visible || d.NextRetryAt != nil {
			t.Errorf("%+v: retry sent = %v, next %v", g, sent, d.NextRetryAt)
		}
		if err := svc.RedeliverByID(ctx, id, f.repoID); g.visible != (err == nil) || !g.visible && !errors.Is(err, service.ErrHiddenDelivery) {
			t.Errorf("%+v: redelivery = %v", g, err)
		}
		if g.visible {
			f.waitForAttempt(t, id, 3)
		}
	}
	if n := f.hits.Load(); n != 6 {
		t.Errorf("deliveries sent = %d, want 6", n)
	}
}

func TestWebhookDispatch_RecordsARedirectAndRetriesIt(t *testing.T) {
	f := newWebhookFixture(t, http.StatusFound)
	svc := service.NewWebhookService(f.store, config.WebhookConfig{AllowLocalNetworks: true})
	wh, err := svc.Create(context.Background(), f.repoID, f.url, "", "push")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	failed := metrics.WebhookDeliveries.WithLabelValues("first", "failure")
	before := promtestutil.ToFloat64(failed)
	svc.Dispatch(f.repoID, "push", map[string]any{"ref": "refs/heads/main"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		ds, err := svc.ListDeliveries(context.Background(), wh.ID, f.repoID)
		if err != nil {
			t.Fatalf("ListDeliveries: %v", err)
		}
		if len(ds) == 1 && ds[0].NextRetryAt != nil {
			if ds[0].ResponseCode != http.StatusFound || ds[0].AttemptCount != 1 {
				t.Errorf("delivery = code %d attempt %d, want 302 attempt 1", ds[0].ResponseCode, ds[0].AttemptCount)
			}
			if delta := promtestutil.ToFloat64(failed) - before; delta != 1 {
				t.Errorf("webhook_deliveries_total{first,failure} delta = %v, want 1", delta)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no scheduled retry recorded; deliveries = %+v", ds)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestWebhookCreate_RefusesPrivateURL(t *testing.T) {
	f := newWebhookFixture(t, http.StatusOK)
	svc := service.NewWebhookService(f.store, config.WebhookConfig{})
	_, err := svc.Create(context.Background(), f.repoID, f.url, "", "push")
	var urlErr *service.WebhookURLError
	if !errors.As(err, &urlErr) {
		t.Fatalf("Create = %v, want WebhookURLError", err)
	}
	hooks, err := svc.ListByRepo(context.Background(), f.repoID)
	if err != nil {
		t.Fatalf("ListByRepo: %v", err)
	}
	if len(hooks) != 0 {
		t.Errorf("refused webhook was stored: %+v", hooks)
	}
}

func TestDispatch_QueuedDeliveryToADeletedHookIsDropped(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			<-release
		}
	}))
	t.Cleanup(srv.Close)
	svc := service.NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	wh, err := svc.Create(context.Background(), repoID, srv.URL, "", "push")
	if err != nil {
		t.Fatal(err)
	}

	svc.Dispatch(repoID, "push", map[string]any{"n": 1})
	svc.Dispatch(repoID, "push", map[string]any{"n": 2})
	deadline := time.Now().Add(5 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := svc.Delete(context.Background(), wh.ID, repoID); err != nil {
		t.Fatal(err)
	}
	close(release)
	testutil.WaitForBackground(t)
	if n := hits.Load(); n != 1 {
		t.Errorf("%d deliveries, want 1: the one queued behind it went to a deleted hook", n)
	}
}

func TestDispatch_ChecksAWaitingDeliveryBeforeItIsSent(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	release, started := make(chan struct{}), make(chan struct{}, 1)
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Ref string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		got = append(got, body.Ref)
		first := len(got) == 1
		mu.Unlock()
		if first {
			started <- struct{}{}
			<-release
		}
	}))
	t.Cleanup(srv.Close)
	svc := service.NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	if _, err := svc.Create(context.Background(), repoID, srv.URL, "", "push"); err != nil {
		t.Fatal(err)
	}
	for _, branch := range []string{"first", "changed", "last"} {
		svc.Dispatch(repoID, "push", map[string]any{"ref": "refs/heads/" + branch, "repository": map[string]any{"id": repoID}})
	}
	<-started
	var listID int64
	if err := db.QueryRow(`INSERT INTO invite_lists (repo_id) VALUES ($1) RETURNING id`, repoID).Scan(&listID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO private_branches (repo_id, name, list_id) VALUES ($1, 'changed', $2)`, repoID, listID)
	close(release)
	testutil.WaitForBackground(t)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"refs/heads/first", "refs/heads/last"}; !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}
