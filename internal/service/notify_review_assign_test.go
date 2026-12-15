package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (e notifyEnv) assignees() *service.AssigneeService {
	return service.NewAssigneeService(store.NewAssigneeStore(e.db), store.NewRepoStore(e.db), store.NewIssueStore(e.db),
		store.NewPullStore(e.db), store.NewUserStore(e.db)).WithThreadSubscriptions(e.threads).WithNotifications(e.notifs)
}

func (e notifyEnv) seedIssue(t *testing.T) int {
	t.Helper()
	if _, err := e.db.Exec(`INSERT INTO issues (repo_id, number, author_id, title, state) VALUES ($1, 2, $2, 'i', 'open')`, e.repoID, e.authorID); err != nil {
		t.Fatal(err)
	}
	return 2
}

func TestRequestReviewers_NotifiesAndSubscribesTheReviewerOnce(t *testing.T) {
	e := newNotifyEnv(t)
	reviewer := model.User{ID: e.reviewerID, Username: e.reviewer}

	for range 2 {
		if err := e.reviews.RequestReviewers(e.ctx, e.owner, e.repo, 1, e.authorID, e.author, []model.User{reviewer}); err != nil {
			t.Fatal(err)
		}
	}

	if got := e.count(t, e.reviewerID, model.NotifReviewRequested); got != 1 {
		t.Errorf("reviewer got %d review_requested notifications, want 1 (a repeat request is not news)", got)
	}
	if got := e.count(t, e.followerID, model.NotifReviewRequested); got != 0 {
		t.Errorf("a thread subscriber got %d review_requested notifications, want 0", got)
	}
	st, err := e.threads.Status(e.ctx, e.reviewerID, e.repoID, model.ThreadKindPull, 1)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != model.ThreadStateSubscribed || st.Reason != model.ThreadReasonReviewRequest {
		t.Errorf("reviewer status = %+v, want subscribed/%s", st, model.ThreadReasonReviewRequest)
	}

	page, err := e.notifs.ListPage(e.ctx, e.reviewerID, store.NotifFilter{State: store.NotifFilterInbox, Reason: store.NotifReasonReviewRequested}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 {
		t.Errorf("Review requested filter shows %d threads, want 1", page.Total)
	}
}

func TestRequestReviewers_SelfRequestIsSilent(t *testing.T) {
	e := newNotifyEnv(t)
	if err := e.reviews.RequestReviewers(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, []model.User{{ID: e.reviewerID, Username: e.reviewer}}); err != nil {
		t.Fatal(err)
	}
	if got := e.count(t, e.reviewerID, model.NotifReviewRequested); got != 0 {
		t.Errorf("a self-request sent %d notifications, want 0", got)
	}
}

func TestRequestReviewers_ReachesAReviewerWhoMutedTheThread(t *testing.T) {
	e := newNotifyEnv(t)
	if err := e.threads.Set(e.ctx, e.reviewerID, e.repoID, model.ThreadKindPull, 1, model.ThreadStateMuted); err != nil {
		t.Fatal(err)
	}
	if err := e.reviews.RequestReviewers(e.ctx, e.owner, e.repo, 1, e.authorID, e.author, []model.User{{ID: e.reviewerID, Username: e.reviewer}}); err != nil {
		t.Fatal(err)
	}
	if got := e.count(t, e.reviewerID, model.NotifReviewRequested); got != 1 {
		t.Errorf("muted reviewer got %d review_requested notifications, want 1: the request is addressed to them", got)
	}
	if st, _ := e.threads.Status(e.ctx, e.reviewerID, e.repoID, model.ThreadKindPull, 1); st.State != model.ThreadStateMuted {
		t.Errorf("the request undid the reviewer's mute: %+v", st)
	}
}

func TestAssign_NotifiesTheAssigneeOncePerAssignment(t *testing.T) {
	e := newNotifyEnv(t)
	issueN := e.seedIssue(t)
	a := e.assignees()

	for range 2 {
		if err := a.AddToIssue(e.ctx, e.owner, e.repo, issueN, e.reviewer, e.authorID, e.author); err != nil {
			t.Fatal(err)
		}
		if err := a.AddToPull(e.ctx, e.owner, e.repo, 1, e.reviewer, e.authorID, e.author); err != nil {
			t.Fatal(err)
		}
	}

	var issues, pulls int
	if err := e.db.QueryRow(`SELECT COUNT(*) FILTER (WHERE subject_kind = 'issue' AND subject_id = $2 AND subject_url LIKE '%/issues/2'),
	                                COUNT(*) FILTER (WHERE subject_kind = 'pull' AND subject_id = 1 AND subject_url LIKE '%/pulls/1')
	                         FROM notifications WHERE user_id = $1 AND type = 'assigned'`, e.reviewerID, issueN).Scan(&issues, &pulls); err != nil {
		t.Fatal(err)
	}
	if issues != 1 || pulls != 1 {
		t.Errorf("assigned notifications: issue %d, pull %d; want 1 each", issues, pulls)
	}
	if got := e.count(t, e.authorID, model.NotifAssigned); got != 0 {
		t.Errorf("the assigner got %d assigned notifications", got)
	}

	page, err := e.notifs.ListPage(e.ctx, e.reviewerID, store.NotifFilter{State: store.NotifFilterInbox, Reason: store.NotifReasonAssigned}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 {
		t.Errorf("Assigned filter shows %d threads, want 2", page.Total)
	}
}

func TestAssign_SelfAssignIsSilent(t *testing.T) {
	e := newNotifyEnv(t)
	if err := e.assignees().AddToPull(e.ctx, e.owner, e.repo, 1, e.reviewer, e.reviewerID, e.reviewer); err != nil {
		t.Fatal(err)
	}
	if got := e.count(t, e.reviewerID, model.NotifAssigned); got != 0 {
		t.Errorf("self-assignment sent %d notifications, want 0", got)
	}
}
