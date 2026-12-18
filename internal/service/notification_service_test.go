package service_test

// Integration tests for NotificationService. All tests require TEST_DATABASE_DSN and skip otherwise.

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// TestNotification_MarkRead_RemovesFromUnread verifies that MarkRead transitions a specific
// notification from unread to read, reducing the unread count.
func TestNotification_MarkRead_RemovesFromUnread(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	actorID := testutil.SeedUser(t, db, "actor_"+suffix)

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}), service.NewEmailService(config.SMTPConfig{}), userSvc)

	// Create a notification directly via the store so we have a known ID.
	n := &model.Notification{
		UserID:    ownerID,
		ActorID:   actorID,
		ActorName: "actor_" + suffix,
		Type:      model.NotifIssueComment,
		RepoID:    repoID,
		RepoName:  "testrepo_" + suffix,
		OwnerName: ownerName,
		SubjectID: 1,
	}
	if err := notifStore.Create(context.Background(), n); err != nil {
		t.Fatalf("Create notification: %v", err)
	}

	before, err := svc.CountUnread(context.Background(), ownerID)
	if err != nil {
		t.Fatalf("CountUnread before: %v", err)
	}
	if before == 0 {
		t.Fatal("want at least 1 unread notification before marking read")
	}

	if err := svc.MarkRead(context.Background(), n.ID, ownerID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	after, err := svc.CountUnread(context.Background(), ownerID)
	if err != nil {
		t.Fatalf("CountUnread after: %v", err)
	}
	if after >= before {
		t.Errorf("unread count must decrease after MarkRead: before=%d after=%d", before, after)
	}
}

// TestNotification_MarkAllRead_ClearsAllUnread verifies that MarkAllRead sets every
// notification for a user to read, bringing the unread count to zero.
func TestNotification_MarkAllRead_ClearsAllUnread(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "actor2_"+suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)

	// Seed two unread notifications.
	for i := range 2 {
		n := &model.Notification{
			UserID:    ownerID,
			ActorID:   actorID,
			ActorName: "actor2_" + suffix,
			Type:      model.NotifIssueClosed,
			RepoID:    repoID,
			RepoName:  "testrepo_" + suffix,
			OwnerName: "testuser_" + suffix,
			SubjectID: int64(i + 1),
		}
		if err := notifStore.Create(context.Background(), n); err != nil {
			t.Fatalf("seed notification %d: %v", i, err)
		}
	}

	if err := svc.MarkAllRead(context.Background(), ownerID); err != nil {
		t.Fatalf("MarkAllRead: %v", err)
	}

	count, err := svc.CountUnread(context.Background(), ownerID)
	if err != nil {
		t.Fatalf("CountUnread: %v", err)
	}
	if count != 0 {
		t.Errorf("want 0 unread after MarkAllRead, got %d", count)
	}
}

// TestNotification_NotifyIssueComment_SelfAction_Silent verifies the self-action
// suppression rule: when the actor is also the issue author, no notification is created
// for the author (they should not receive notifications for their own actions).
func TestNotification_NotifyIssueComment_SelfAction_Silent(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, authorID, ownerName, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)

	before, _ := svc.CountUnread(context.Background(), authorID)

	// Actor and issue author are the same user — self-action must be suppressed.
	issue := model.Issue{
		ID:       1,
		Number:   1,
		AuthorID: authorID,
	}
	repo := model.Repository{
		ID:        repoID,
		Name:      "testrepo_" + suffix,
		OwnerName: ownerName,
	}
	svc.NotifyIssueComment(context.Background(), repo, issue, authorID, ownerName)

	after, _ := svc.CountUnread(context.Background(), authorID)
	if after > before {
		t.Error("self-action must not create a notification for the actor")
	}
}

// TestNotification_NotifyIssueComment_DifferentActor_CreatesNotification verifies that
// when a different user comments on an issue, the issue author receives a notification.
func TestNotification_NotifyIssueComment_DifferentActor_CreatesNotification(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "commenter_"+suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, authorID, ownerName, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)

	before, _ := svc.CountUnread(context.Background(), authorID)

	issue := model.Issue{
		ID:       2,
		Number:   2,
		AuthorID: authorID,
	}
	repo := model.Repository{
		ID:        repoID,
		Name:      "testrepo_" + suffix,
		OwnerName: ownerName,
	}
	// Actor is different from author — author should receive the notification.
	svc.NotifyIssueComment(context.Background(), repo, issue, actorID, "commenter_"+suffix)

	after, _ := svc.CountUnread(context.Background(), authorID)
	if after <= before {
		t.Error("issue author must receive a notification when a different user comments")
	}
}

// TestNotification_List_ReturnsCreatedNotifications verifies that List returns all
// notifications for a given user, including those just created.
func TestNotification_List_ReturnsCreatedNotifications(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "lister_actor_"+suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)

	n := &model.Notification{
		UserID:    userID,
		ActorID:   actorID,
		ActorName: "lister_actor_" + suffix,
		Type:      model.NotifPRComment,
		RepoID:    repoID,
		RepoName:  "testrepo_" + suffix,
		OwnerName: "testuser_" + suffix,
		SubjectID: 5,
	}
	if err := notifStore.Create(context.Background(), n); err != nil {
		t.Fatalf("seed: %v", err)
	}

	notifs, err := svc.List(context.Background(), userID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(notifs) == 0 {
		t.Error("List must return at least the notification we just created")
	}
}

func TestNotification_ListPage_ClampsAndCounts(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "actor_"+suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)

	ctx := context.Background()
	total := service.NotificationsPerPage + 3
	var firstID int64
	for i := 1; i <= total; i++ {
		n := &model.Notification{
			UserID: userID, ActorID: actorID, ActorName: "a", Type: model.NotifIssueComment,
			RepoID: repoID, RepoName: suffix, OwnerName: "testuser_" + suffix, SubjectID: int64(i),
		}
		if err := notifStore.Create(ctx, n); err != nil {
			t.Fatalf("seed: %v", err)
		}
		if i == 1 {
			firstID = n.ID
		}
	}
	if err := svc.MarkRead(ctx, firstID, userID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	p, err := svc.ListPage(ctx, userID, store.NotifFilter{State: "inbox"}, 99)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.TotalPages != 2 || p.Page != 2 || len(p.Items) != 3 {
		t.Errorf("clamped page = %d/%d with %d items; want 2/2 with 3", p.Page, p.TotalPages, len(p.Items))
	}
	if p.InboxCount != total || p.UnreadCount != total-1 || p.ReadCount != 1 {
		t.Errorf("counts = %d/%d/%d", p.InboxCount, p.UnreadCount, p.ReadCount)
	}

	read, err := svc.ListPage(ctx, userID, store.NotifFilter{State: "read"}, 0)
	if err != nil || read.Page != 1 || read.TotalPages != 1 || len(read.Items) != 1 {
		t.Errorf("read page = %+v, %v", read, err)
	}
}

func TestNotification_ListUnreadForDigest_SkipsTypesToggledOff(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "actor_"+suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, userID, ownerName, suffix)

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}), service.NewEmailService(config.SMTPConfig{}), userSvc)
	ctx := context.Background()

	prefs := model.NotificationPrefs{EmailNotifications: true, EmailDigest: model.EmailDigestDaily, NotifyPRReview: true, NotifyMention: false}
	if err := userSvc.UpdateNotificationPrefs(ctx, userID, prefs); err != nil {
		t.Fatalf("UpdateNotificationPrefs: %v", err)
	}
	for i, typ := range []model.NotificationType{model.NotifMention, model.NotifPRReview, model.NotifIssueComment} {
		n := &model.Notification{
			UserID:    userID,
			ActorID:   actorID,
			ActorName: "actor_" + suffix,
			Type:      typ,
			RepoID:    repoID,
			RepoName:  "testrepo_" + suffix,
			OwnerName: ownerName,
			SubjectID: int64(i + 1),
		}
		if err := notifStore.Create(ctx, n); err != nil {
			t.Fatalf("seed %s notification: %v", typ, err)
		}
	}

	u, err := userSvc.GetByID(ctx, userID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	got, err := svc.ListUnreadForDigest(ctx, u, model.EmailDigestDaily)
	if err != nil {
		t.Fatalf("ListUnreadForDigest: %v", err)
	}
	types := map[model.NotificationType]bool{}
	for _, n := range got {
		types[n.Type] = true
	}
	if types[model.NotifMention] {
		t.Error("digest includes a mention although notify_mention is off")
	}
	if len(got) != 2 || !types[model.NotifPRReview] || !types[model.NotifIssueComment] {
		t.Errorf("digest types = %v, want pr_review and issue_comment", types)
	}
}

func TestNotification_NotifyDiscussionReply_NotifiesDiscussionAuthor(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	// Seeded first so its cleanup runs after the repo's cascade removes notifications referencing it.
	actorID := testutil.SeedUser(t, db, "actor_"+suffix)
	authorID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, authorID, ownerName, suffix)

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	svc := service.NewNotificationService(store.NewNotificationStore(db), store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}), service.NewEmailService(config.SMTPConfig{}), userSvc)
	ctx := context.Background()
	repo := model.Repository{ID: repoID, Name: "testrepo_" + suffix, OwnerName: ownerName}

	svc.NotifyDiscussionReply(ctx, repo, model.Discussion{AuthorID: authorID, Number: 7}, actorID, "actor_"+suffix)

	got, err := svc.List(ctx, authorID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d notifications, want 1 discussion_reply", len(got))
	}
	n := got[0]
	if n.Type != model.NotifDiscussionReply || n.SubjectID != 7 || n.ActorID != actorID {
		t.Errorf("notification = %+v, want discussion_reply #7 from actor %d", n, actorID)
	}
	if want := "/" + ownerName + "/testrepo_" + suffix + "/discussions/7"; n.SubjectURL != want {
		t.Errorf("SubjectURL = %q, want %q", n.SubjectURL, want)
	}
}

func TestNotification_ListPage_CountsThreadsAndNormalisesReason(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	actorID := testutil.SeedUser(t, db, "actor_"+suffix)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+suffix, suffix)

	notifStore := store.NewNotificationStore(db)
	svc := service.NewNotificationService(notifStore, store.NewWatchStore(db), service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		service.NewEmailService(config.SMTPConfig{}),
		service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"}),
	)
	ctx := context.Background()
	notify := func(typ model.NotificationType, number int64) int64 {
		n := &model.Notification{
			UserID: userID, ActorID: actorID, ActorName: "a", Type: typ, RepoID: repoID, RepoName: suffix,
			OwnerName: "testuser_" + suffix, SubjectID: number, SubjectKind: model.ThreadKindIssue,
		}
		if err := notifStore.Create(ctx, n); err != nil {
			t.Fatalf("seed: %v", err)
		}
		return n.ID
	}
	first := notify(model.NotifIssueComment, 1)
	notify(model.NotifIssueComment, 1)
	notify(model.NotifMention, 2)
	if err := svc.MarkRead(ctx, first, userID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	p, err := svc.ListPage(ctx, userID, store.NotifFilter{State: "inbox", Reason: "bogus"}, 1)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.Reason != "" || p.Total != 2 || len(p.Items) != 2 {
		t.Errorf("bogus reason = %q, total %d, %d items; want any reason, 2 threads", p.Reason, p.Total, len(p.Items))
	}
	if p.InboxCount != 2 || p.UnreadCount != 2 || p.ReadCount != 1 {
		t.Errorf("counts = %d/%d/%d; want threads 2/2/1", p.InboxCount, p.UnreadCount, p.ReadCount)
	}

	m, err := svc.ListPage(ctx, userID, store.NotifFilter{State: "unread", Reason: store.NotifReasonMention}, 1)
	if err != nil {
		t.Fatalf("ListPage(mention): %v", err)
	}
	if m.Reason != store.NotifReasonMention || m.Total != 1 || m.InboxCount != 1 || m.ReadCount != 0 {
		t.Errorf("mention page = %+v; the sidebar counts follow the reason", m)
	}
	if want := (service.NotifTabCounts{Inbox: 2, Unread: 2, Read: 1}); m.All != want {
		t.Errorf("mention page All = %+v; want the unfiltered %+v", m.All, want)
	}
	if !m.Filtered() || p.Filtered() {
		t.Errorf("Filtered() = %v for the reason, %v for none; want true, false", m.Filtered(), p.Filtered())
	}
}
