package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type notifyEnv struct {
	db          *sql.DB
	comments    *service.PullLineCommentService
	reviews     *service.PullReviewService
	threads     *service.ThreadSubscriptionService
	notifs      *service.NotificationService
	webhooks    *service.WebhookService
	repoID      int64
	owner, repo string
	authorID    int64 // owns the repo and the pull request
	reviewerID  int64
	followerID  int64
	reviewer    string
	author      string
	ctx         context.Context
}

func newNotifyEnv(t *testing.T) notifyEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	e := notifyEnv{db: db, ctx: context.Background(), owner: "testuser_" + suffix, repo: "testrepo_" + suffix}
	e.authorID = testutil.SeedUser(t, db, suffix)
	e.reviewerID = testutil.SeedUser(t, db, suffix+"_rv")
	e.followerID = testutil.SeedUser(t, db, suffix+"_fo")
	e.author, e.reviewer = e.owner, "testuser_"+suffix+"_rv"
	e.repoID = testutil.SeedRepo(t, db, e.authorID, e.owner, suffix)
	if _, err := db.Exec(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		 VALUES ($1, 1, $2, 'p', 'open', 'feature', 'main')`, e.repoID, e.authorID); err != nil {
		t.Fatal(err)
	}

	watches := store.NewWatchStore(db)
	repoStore, userStore := store.NewRepoStore(db), store.NewUserStore(db)
	e.threads = service.NewThreadSubscriptionService(store.NewThreadSubscriptionStore(db), watches)
	repoSvc := service.NewRepoService(repoStore, userStore, store.NewOrgStore(db), nil, nil, config.GitConfig{})
	userSvc := service.NewUserService(userStore, config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	notifs := service.NewNotificationService(store.NewNotificationStore(db), watches, repoSvc, service.NewEmailService(config.SMTPConfig{}), userSvc).
		WithThreadSubscriptions(e.threads)
	e.notifs = notifs
	e.webhooks = service.NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{AllowLocalNetworks: true})

	code := service.NewCodeService(config.GitConfig{ReposRoot: t.TempDir()})
	e.comments = service.NewPullLineCommentService(store.NewPullLineCommentStore(db), store.NewPullReviewThreadStore(db),
		store.NewPullStore(db), repoStore, code).WithWriteAccess(allowWrites{}).WithThreadSubscriptions(e.threads).WithNotifications(notifs)
	e.reviews = service.NewPullReviewService(store.NewPullReviewStore(db), store.NewPullStore(db), repoStore, nil).
		WithThreadSubscriptions(e.threads).WithNotifications(notifs, e.webhooks)
	if err := e.threads.Set(e.ctx, e.followerID, e.repoID, model.ThreadKindPull, 1, model.ThreadStateSubscribed); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e notifyEnv) count(t *testing.T, userID int64, typ model.NotificationType) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id=$1 AND type=$2`, userID, string(typ)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e notifyEnv) comment(t *testing.T, userID int64, name string, threadID int64, line int, body string) *model.PullLineComment {
	t.Helper()
	c, err := e.comments.Create(e.ctx, e.owner, e.repo, 1, userID, name, threadID, "a.go", "right", line, body)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return c
}

func TestLineComment_ReplyNotifiesSubscribersButNotItsOwnAuthor(t *testing.T) {
	e := newNotifyEnv(t)
	root := e.comment(t, e.reviewerID, e.reviewer, 0, 3, "root")
	before := e.count(t, e.followerID, model.NotifPRComment)
	authorBefore := e.count(t, e.authorID, model.NotifPRComment)

	e.comment(t, e.authorID, e.author, root.ThreadID, 0, "reply")

	if got := e.count(t, e.followerID, model.NotifPRComment); got != before+1 {
		t.Errorf("the subscriber's pr_comment count = %d, want %d", got, before+1)
	}
	if got := e.count(t, e.authorID, model.NotifPRComment); got != authorBefore {
		t.Errorf("the replier was notified of their own reply: %d, want %d", got, authorBefore)
	}
	if got := e.count(t, e.reviewerID, model.NotifPRComment); got != 1 {
		t.Errorf("the thread starter got %d pr_comment notifications, want 1 (the reply, not their own comment)", got)
	}
}

func TestLineComment_PublishedCommentAutoSubscribesItsAuthor(t *testing.T) {
	e := newNotifyEnv(t)
	root := e.comment(t, e.authorID, e.author, 0, 3, "root")
	e.comment(t, e.reviewerID, e.reviewer, root.ThreadID, 0, "reply")

	st, err := e.threads.Status(e.ctx, e.reviewerID, e.repoID, model.ThreadKindPull, 1)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != model.ThreadStateSubscribed || st.Reason != model.ThreadReasonComment {
		t.Errorf("replier status = %+v, want subscribed/comment", st)
	}
}

func TestPendingReview_PendingCommentsNotifyNoOneAndSubmitSendsOnePrReview(t *testing.T) {
	e := newNotifyEnv(t)
	for _, line := range []int{3, 4} {
		if _, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", line, "held"); err != nil {
			t.Fatal(err)
		}
	}
	for _, uid := range []int64{e.authorID, e.followerID} {
		if got := e.count(t, uid, model.NotifPRComment) + e.count(t, uid, model.NotifPRReview); got != 0 {
			t.Fatalf("user %d has %d notifications for pending comments, want 0", uid, got)
		}
	}
	st, _ := e.threads.Status(e.ctx, e.reviewerID, e.repoID, model.ThreadKindPull, 1)
	if st.State == model.ThreadStateSubscribed && st.Reason == model.ThreadReasonComment {
		t.Error("a pending comment subscribed its author as a commenter")
	}

	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "changes_requested", "fix these", ""); err != nil {
		t.Fatal(err)
	}

	for _, uid := range []int64{e.authorID, e.followerID} {
		if got := e.count(t, uid, model.NotifPRReview); got != 1 {
			t.Errorf("user %d got %d pr_review notifications, want 1", uid, got)
		}
		if got := e.count(t, uid, model.NotifPRComment); got != 0 {
			t.Errorf("user %d got %d pr_comment notifications for the published comments, want 0", uid, got)
		}
	}
	if got := e.count(t, e.reviewerID, model.NotifPRReview); got != 0 {
		t.Errorf("the reviewer was notified of their own review: %d", got)
	}
}

type caughtReview struct {
	event string
	body  []byte
}

func catchHooks(t *testing.T) (url string, hits func() []caughtReview) {
	t.Helper()
	var mu sync.Mutex
	var got []caughtReview
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, caughtReview{r.Header.Get("X-Cloudzilla-Event"), body})
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []caughtReview {
		mu.Lock()
		defer mu.Unlock()
		return append([]caughtReview(nil), got...)
	}
}

func waitForHits(t *testing.T, hits func() []caughtReview, n int) []caughtReview {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(hits()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("got %d deliveries, want %d", len(hits()), n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	return hits()
}

type reviewHook struct {
	Action      string `json:"action"`
	PullRequest struct {
		Number int `json:"number"`
	} `json:"pull_request"`
	Review struct {
		State  string `json:"state"`
		Body   string `json:"body"`
		Author struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"review"`
	Comments []struct {
		ThreadID int64  `json:"thread_id"`
		Path     string `json:"path"`
		Side     string `json:"side"`
		Line     int    `json:"line"`
		Body     string `json:"body"`
	} `json:"comments"`
}

func TestSubmitReview_WebhookReachesSubscribedHooksOnlyWithTheComments(t *testing.T) {
	e := newNotifyEnv(t)
	subscribedURL, subscribed := catchHooks(t)
	otherURL, other := catchHooks(t)
	if _, err := e.webhooks.Create(e.ctx, e.repoID, subscribedURL, "", "push,pull_request_review"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.webhooks.Create(e.ctx, e.repoID, otherURL, "", ""); err != nil {
		t.Fatal(err)
	}
	pending, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", 7, "use a lock")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "changes_requested", "see notes", ""); err != nil {
		t.Fatal(err)
	}

	got := waitForHits(t, subscribed, 1)
	if len(got) != 1 || got[0].event != "pull_request_review" {
		t.Fatalf("subscribed hook got %+v, want one pull_request_review", got)
	}
	if n := len(other()); n != 0 {
		t.Errorf("an unsubscribed hook got %d deliveries", n)
	}
	var p reviewHook
	if err := json.Unmarshal(got[0].body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Action != "submitted" || p.PullRequest.Number != 1 || p.Review.State != "changes_requested" || p.Review.Body != "see notes" || p.Review.Author.Name != e.reviewer {
		t.Errorf("payload = %s", got[0].body)
	}
	if len(p.Comments) != 1 || p.Comments[0].ThreadID != pending.ThreadID || p.Comments[0].Path != "a.go" ||
		p.Comments[0].Side != "right" || p.Comments[0].Line != 7 || p.Comments[0].Body != "use a lock" {
		t.Errorf("comments = %+v", p.Comments)
	}
}

func TestSubmitReview_WebhookReportsCommentedOverAStandingApprove(t *testing.T) {
	e := newNotifyEnv(t)
	url, hits := catchHooks(t)
	if _, err := e.webhooks.Create(e.ctx, e.repoID, url, "", "pull_request_review"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "approved", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", 3, "after approval"); err != nil {
		t.Fatal(err)
	}

	stored, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", "")
	if err != nil {
		t.Fatal(err)
	}

	got := waitForHits(t, hits, 2)
	var p reviewHook
	if err := json.Unmarshal(got[1].body, &p); err != nil {
		t.Fatal(err)
	}
	if stored.State != model.PRReviewApproved || p.Review.State != "commented" || len(p.Comments) != 1 {
		t.Errorf("stored %s, reported %q with %d comments; want approved, commented, 1", stored.State, p.Review.State, len(p.Comments))
	}
}
