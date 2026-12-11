package service_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type retentionFixture struct {
	db                                 *sql.DB
	oldDelivery, newDelivery, retrying int64
	oldRead, oldUnread, newRead        int64
}

func seedRetention(t *testing.T) retentionFixture {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)
	var hookID int64
	if err := db.QueryRow(`INSERT INTO webhooks (repo_id, url) VALUES ($1, 'https://hooks.test.invalid') RETURNING id`, repoID).Scan(&hookID); err != nil {
		t.Fatal(err)
	}
	delivery := func(age time.Duration, retry bool) int64 {
		var next any
		if retry {
			next = time.Now().Add(time.Minute)
		}
		var id int64
		if err := db.QueryRow(`INSERT INTO webhook_deliveries (webhook_id, event, payload, delivered_at, next_retry_at)
			VALUES ($1, 'push', '{}', NOW() - $2::interval, $3) RETURNING id`, hookID, age.String(), next).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	notif := func(age time.Duration, read bool) int64 {
		var id int64
		if err := db.QueryRow(`INSERT INTO notifications (user_id, actor_id, type, repo_id, subject_id, read, created_at)
			VALUES ($1, $1, 'issue_comment', $2, 1, $3, NOW() - $4::interval) RETURNING id`, userID, repoID, read, age.String()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	const old, recent = 40 * 24 * time.Hour, time.Hour
	return retentionFixture{
		db:          db,
		oldDelivery: delivery(old, false), newDelivery: delivery(recent, false), retrying: delivery(old, true),
		oldRead: notif(old, true), oldUnread: notif(old, false), newRead: notif(recent, true),
	}
}

func exists(t *testing.T, db *sql.DB, table string, id int64) bool {
	t.Helper()
	var ok bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1)`, id).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestRetentionSweep_DeletesOnlyExpiredDeliveriesAndReadNotifications(t *testing.T) {
	f := seedRetention(t)
	svc := service.NewRetentionService(store.NewWebhookStore(f.db), store.NewNotificationStore(f.db), config.RetentionConfig{
		WebhookDeliveries: 30 * 24 * time.Hour, ReadNotifications: 30 * 24 * time.Hour,
	})

	if err := svc.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	for _, c := range []struct {
		table string
		id    int64
		want  bool
		what  string
	}{
		{"webhook_deliveries", f.oldDelivery, false, "expired delivery"},
		{"webhook_deliveries", f.newDelivery, true, "recent delivery"},
		{"webhook_deliveries", f.retrying, true, "delivery still due a retry"},
		{"notifications", f.oldRead, false, "expired read notification"},
		{"notifications", f.oldUnread, true, "old unread notification"},
		{"notifications", f.newRead, true, "recent read notification"},
	} {
		if got := exists(t, f.db, c.table, c.id); got != c.want {
			t.Errorf("%s: exists=%v, want %v", c.what, got, c.want)
		}
	}
}

func TestRetentionSweep_ZeroKeepsEverything(t *testing.T) {
	f := seedRetention(t)
	svc := service.NewRetentionService(store.NewWebhookStore(f.db), store.NewNotificationStore(f.db), config.RetentionConfig{})

	if err := svc.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	if !exists(t, f.db, "webhook_deliveries", f.oldDelivery) || !exists(t, f.db, "notifications", f.oldRead) {
		t.Error("a zero retention must keep rows forever")
	}
}
