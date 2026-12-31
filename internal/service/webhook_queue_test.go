package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestDispatch_OverflowIsLeftToTheRetryWorker(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
	}))
	t.Cleanup(srv.Close)
	// Registered after srv.Close so it runs first: Close waits for the stuck handler.
	t.Cleanup(func() { close(release) })
	svc := NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	svc.queueMax = 1
	wh, err := svc.Create(context.Background(), repoID, srv.URL, "", "push")
	if err != nil {
		t.Fatal(err)
	}

	svc.Dispatch(repoID, "push", map[string]any{"n": 1})
	svc.Dispatch(repoID, "push", map[string]any{"n": 2})

	var deferred int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := db.QueryRow(`SELECT count(*) FROM webhook_deliveries WHERE webhook_id = $1 AND next_retry_at IS NOT NULL AND attempt_count = 0`, wh.ID).Scan(&deferred); err != nil {
			t.Fatal(err)
		}
		if deferred == 1 && hits.Load() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if deferred != 1 {
		t.Errorf("%d deferred deliveries, want the overflow recorded for the retry worker", deferred)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d sends while the first is stuck, want 1", n)
	}
}

func TestRetryPending_SkipsADisabledHook(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	svc := NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	wh, err := svc.Create(context.Background(), repoID, srv.URL, "", "push")
	if err != nil {
		t.Fatal(err)
	}
	svc.deferToRetry(context.Background(), *wh, "push", []byte(`{}`), model.WebhookSubject{}, time.Now())
	// Due by the database's clock too, which can run behind this one.
	testutil.Exec(t, db, `UPDATE webhook_deliveries SET next_retry_at = NOW() WHERE webhook_id = $1`, wh.ID)
	testutil.Exec(t, db, `UPDATE webhooks SET active = FALSE WHERE id = $1`, wh.ID)

	if err := svc.RetryPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	var due int
	if err := db.QueryRow(`SELECT count(*) FROM webhook_deliveries WHERE webhook_id = $1 AND next_retry_at IS NOT NULL`, wh.ID).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 || due != 0 {
		t.Errorf("disabled hook: %d sends, %d still due; want 0 and 0", hits.Load(), due)
	}
}
