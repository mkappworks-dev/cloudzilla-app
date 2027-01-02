package service

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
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

func deliveriesOf(t *testing.T, db *sql.DB, hookID int64) (n int) {
	t.Helper()
	if err := db.QueryRow(`SELECT count(*) FROM webhook_deliveries WHERE webhook_id = $1`, hookID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDispatch_ShutdownWaitsForTheDeliveriesInTheQueue(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	unblock := sync.OnceFunc(func() { close(release) })
	// Registered after srv.Close so it runs first: Close waits for the stuck handler.
	t.Cleanup(unblock)
	svc := NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	wh, err := svc.Create(context.Background(), repoID, srv.URL, "", "push")
	if err != nil {
		t.Fatal(err)
	}

	svc.Dispatch(repoID, "push", map[string]any{"n": 1})
	svc.Dispatch(repoID, "push", map[string]any{"n": 2})

	short, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := concurrency.Wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Wait = %v while the receiver holds a delivery, want a deadline error", err)
	}
	unblock()
	long, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := concurrency.Wait(long); err != nil {
		t.Fatal(err)
	}
	if n := deliveriesOf(t, db, wh.ID); n != 2 {
		t.Errorf("%d deliveries recorded after Wait, want 2", n)
	}
}

type panicsOnce struct {
	panicked atomic.Bool
	next     http.RoundTripper
}

func (p *panicsOnce) RoundTrip(r *http.Request) (*http.Response, error) {
	if p.panicked.CompareAndSwap(false, true) {
		panic("boom")
	}
	return p.next.RoundTrip(r)
}

func TestDispatch_APanicInOneDeliveryDoesNotStopTheQueue(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	svc := NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	svc.client.Transport = &panicsOnce{next: svc.client.Transport}
	if _, err := svc.Create(context.Background(), repoID, srv.URL, "", "push"); err != nil {
		t.Fatal(err)
	}

	svc.Dispatch(repoID, "push", map[string]any{"n": 1})
	svc.Dispatch(repoID, "push", map[string]any{"n": 2})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := concurrency.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d deliveries sent after the one that panicked, want 1", n)
	}
	if n := len(svc.queues); n != 0 {
		t.Errorf("%d queues left, want none", n)
	}
}

func TestRetryPending_APanicInOneRetryIsContained(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	svc := NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})
	svc.client.Transport = &panicsOnce{next: svc.client.Transport}
	wh, err := svc.Create(context.Background(), repoID, "http://127.0.0.1:1", "", "push")
	if err != nil {
		t.Fatal(err)
	}
	svc.deferToRetry(context.Background(), *wh, "push", []byte(`{}`), model.WebhookSubject{}, time.Now())
	// Due by the database's clock too, which can run behind this one.
	testutil.Exec(t, db, `UPDATE webhook_deliveries SET next_retry_at = NOW() WHERE webhook_id = $1`, wh.ID)

	if err := svc.RetryPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !svc.client.Transport.(*panicsOnce).panicked.Load() {
		t.Error("the retry was not sent")
	}
}
