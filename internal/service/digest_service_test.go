package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type digestHarness struct {
	svc  *DigestService
	mu   sync.Mutex
	sent map[string]int
	fail bool
}

func newDigestHarness(t *testing.T) (*digestHarness, string) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	testutil.Exec(t, db, `UPDATE users SET email_notifications = TRUE, email_digest = 'daily' WHERE id = $1`, userID)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)
	if err := store.NewNotificationStore(db).Create(context.Background(), &model.Notification{
		UserID: userID, ActorID: userID, ActorName: "someone", Type: model.NotifIssueComment,
		RepoID: repoID, RepoName: "testrepo_" + suffix, OwnerName: "testuser_" + suffix,
		SubjectID: 1, SubjectURL: "/x/y/issues/1", SubjectTitle: "t",
	}); err != nil {
		t.Fatalf("seed notification: %v", err)
	}

	h := &digestHarness{sent: map[string]int{}}
	mail := NewEmailService(config.SMTPConfig{})
	mail.send = func(to, _, _ string) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.fail {
			return errors.New("smtp down")
		}
		h.sent[to]++
		return nil
	}
	h.svc = NewDigestService(store.NewUserStore(db), NewNotificationService(store.NewNotificationStore(db), nil, nil, nil, nil), mail)
	return h, "testuser_" + suffix + "@test.invalid"
}

// A Tuesday, so only daily digests are due.
var digestSlot = time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)

func TestDigestSend_TwoInstancesSameSlot_SendOneDigest(t *testing.T) {
	h, email := newDigestHarness(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); h.svc.Send(ctx, digestSlot) }()
	}
	wg.Wait()

	if got := h.sent[email]; got != 1 {
		t.Errorf("want one digest across two instances, got %d", got)
	}
}

func TestDigestSend_NextSlot_SendsAgain(t *testing.T) {
	h, email := newDigestHarness(t)
	ctx := context.Background()

	h.svc.Send(ctx, digestSlot)
	h.svc.Send(ctx, digestSlot.Add(24*time.Hour))

	if got := h.sent[email]; got != 2 {
		t.Errorf("want a digest per slot, got %d", got)
	}
}

func TestDigestSend_SendFails_CountsTheFailure(t *testing.T) {
	h, _ := newDigestHarness(t)
	h.fail = true

	res := h.svc.Send(context.Background(), digestSlot)

	if res.Failed == 0 {
		t.Errorf("want the failed send counted, got %+v", res)
	}
}

func TestNextDigestSlot(t *testing.T) {
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 8, 7, 59, 0, 0, time.UTC), time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := nextDigestSlot(c.now); !got.Equal(c.want) {
			t.Errorf("nextDigestSlot(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}
