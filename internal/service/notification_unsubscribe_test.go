package service

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestUnsubscribe_MutesTheThreadOrTurnsOffEmail(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)
	testutil.Exec(t, db, `UPDATE users SET email_notifications = TRUE, notify_mention = TRUE WHERE id = $1`, userID)

	users := store.NewUserStore(db)
	threads := NewThreadSubscriptionService(store.NewThreadSubscriptionStore(db), store.NewWatchStore(db))
	repoSvc := NewRepoService(store.NewRepoStore(db), users, store.NewOrgStore(db), nil, nil, config.GitConfig{})
	notifs := NewNotificationService(store.NewNotificationStore(db), store.NewWatchStore(db), repoSvc, NewEmailService(config.SMTPConfig{}),
		NewUserService(users, config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})).WithThreadSubscriptions(threads).WithUnsubscribeLinks("k")
	keys := newUnsubscribeKeys("k")

	v, err := notifs.Unsubscribe(ctx, keys.token(UnsubscribeTarget{UserID: userID, RepoID: repoID, Kind: model.ThreadKindIssue, Number: 4}))
	if err != nil {
		t.Fatal(err)
	}
	if want := "testuser_" + suffix + "/testrepo_" + suffix + "#4"; v.Thread != want {
		t.Errorf("Thread = %q, want %q", v.Thread, want)
	}
	if st, _ := threads.Status(ctx, userID, repoID, model.ThreadKindIssue, 4); st.State != model.ThreadStateMuted {
		t.Errorf("thread status = %+v, want muted", st)
	}
	if u, _ := users.GetByID(ctx, userID); !u.EmailNotifications {
		t.Error("muting a thread turned off all email")
	}

	if _, err := notifs.Unsubscribe(ctx, keys.token(UnsubscribeTarget{UserID: userID})); err != nil {
		t.Fatal(err)
	}
	if u, _ := users.GetByID(ctx, userID); u.EmailNotifications || !u.NotifyMention {
		t.Errorf("after an all-email unsubscribe: email %v, mention toggle %v; want off, kept", u.EmailNotifications, u.NotifyMention)
	}

	if _, err := notifs.Unsubscribe(ctx, "nonsense"); err != ErrBadUnsubscribeToken {
		t.Errorf("bad token err = %v", err)
	}
}
