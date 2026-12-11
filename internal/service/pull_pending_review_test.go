package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type allowWrites struct{}

func (allowWrites) CanWrite(context.Context, *model.Repository, int64) bool { return true }

type pendingEnv struct {
	db                  *sql.DB
	comments            *service.PullLineCommentService
	reviews             *service.PullReviewService
	owner, repo         string
	reviewerID, otherID int64
	reviewer, other     string
	pullID              int64
	ctx                 context.Context
}

func newPendingEnv(t *testing.T) pendingEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner, repo := "testuser_"+suffix, "testrepo_"+suffix
	repoID := testutil.SeedRepo(t, db, ownerID, owner, suffix)
	e := pendingEnv{db: db, owner: owner, repo: repo, ctx: context.Background(),
		reviewerID: testutil.SeedUser(t, db, suffix+"_rv"), otherID: testutil.SeedUser(t, db, suffix+"_ot")}
	e.reviewer, e.other = "testuser_"+suffix+"_rv", "testuser_"+suffix+"_ot"
	if err := db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		 VALUES ($1, 1, $2, 'p', 'open', 'feature', 'main') RETURNING id`, repoID, ownerID).Scan(&e.pullID); err != nil {
		t.Fatal(err)
	}
	code := service.NewCodeService(config.GitConfig{ReposRoot: t.TempDir()})
	e.comments = service.NewPullLineCommentService(store.NewPullLineCommentStore(db), store.NewPullReviewThreadStore(db),
		store.NewPullStore(db), store.NewRepoStore(db), code).WithWriteAccess(allowWrites{})
	e.reviews = service.NewPullReviewService(store.NewPullReviewStore(db), store.NewPullStore(db), store.NewRepoStore(db), nil)
	return e
}

func (e pendingEnv) pending(t *testing.T, threadID int64, line int, body string) *model.PullLineComment {
	t.Helper()
	c, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, threadID, "a.go", "right", line, body)
	if err != nil {
		t.Fatalf("CreatePending: %v", err)
	}
	return c
}

func (e pendingEnv) visible(t *testing.T, viewerID int64) int {
	t.Helper()
	list, err := e.comments.ListByPull(e.ctx, e.owner, e.repo, 1, viewerID)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestPendingReview_OnlyTheAuthorSeesItsCommentsAndThreads(t *testing.T) {
	e := newPendingEnv(t)
	c := e.pending(t, 0, 3, "held")
	if c.PendingReviewID == nil {
		t.Fatal("a pending comment must carry its pending review")
	}
	for name, viewer := range map[string]int64{"another user": e.otherID, "anonymous": 0} {
		if n := e.visible(t, viewer); n != 0 {
			t.Errorf("%s sees %d comments, want none", name, n)
		}
		if th, err := e.comments.ListThreads(e.ctx, e.pullID, viewer); err != nil || len(th) != 0 {
			t.Errorf("%s sees %d threads, %v; want none", name, len(th), err)
		}
		if _, err := e.comments.GetThread(e.ctx, c.ThreadID, viewer); err == nil {
			t.Errorf("%s got the pending thread", name)
		}
		if _, err := e.comments.GetComment(e.ctx, c.ID, viewer); err == nil {
			t.Errorf("%s got the pending comment", name)
		}
	}
	if n := e.visible(t, e.reviewerID); n != 1 {
		t.Errorf("the author sees %d comments, want 1", n)
	}
	if _, err := e.comments.Create(e.ctx, e.owner, e.repo, 1, e.otherID, e.other, c.ThreadID, "", "", 0, "reply"); !errors.Is(err, service.ErrThreadNotFound) {
		t.Errorf("reply to another user's pending thread = %v, want ErrThreadNotFound", err)
	}
	if _, err := e.comments.Update(e.ctx, c.ID, e.otherID, "x"); err == nil {
		t.Error("another user edited a pending comment")
	}
	if gone, err := e.comments.Delete(e.ctx, e.owner, e.repo, c.ID, e.otherID); err != nil || gone {
		t.Errorf("another user's delete = %v, %v; want it ignored", gone, err)
	}
	if n := e.visible(t, e.reviewerID); n != 1 {
		t.Errorf("the pending comment was deleted by another user")
	}
}

func TestPendingReview_RequiresWriteAccessAnOpenPullAndNoDraft(t *testing.T) {
	e := newPendingEnv(t)
	noWrite := service.NewPullLineCommentService(store.NewPullLineCommentStore(e.db), store.NewPullReviewThreadStore(e.db),
		store.NewPullStore(e.db), store.NewRepoStore(e.db), nil)
	if _, err := noWrite.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", 1, "x"); !errors.Is(err, service.ErrPendingNotAllowed) {
		t.Errorf("no access check = %v, want ErrPendingNotAllowed", err)
	}
	testutil.Exec(t, e.db, `UPDATE pull_requests SET is_draft = true WHERE id = $1`, e.pullID)
	if _, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", 1, "x"); !errors.Is(err, service.ErrPullIsDraft) {
		t.Errorf("draft = %v, want ErrPullIsDraft", err)
	}
	testutil.Exec(t, e.db, `UPDATE pull_requests SET is_draft = false, state = 'closed' WHERE id = $1`, e.pullID)
	if _, err := e.comments.CreatePending(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, 0, "a.go", "right", 1, "x"); !errors.Is(err, service.ErrPullNotOpen) {
		t.Errorf("closed = %v, want ErrPullNotOpen", err)
	}
}

func TestSubmitReview_PublishesEveryPendingCommentAndASecondSubmitStartsClean(t *testing.T) {
	e := newPendingEnv(t)
	first := e.pending(t, 0, 3, "one")
	e.pending(t, 0, 4, "two")
	rv, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "approved", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := e.visible(t, e.otherID); n != 2 {
		t.Errorf("another user sees %d comments after submit, want both", n)
	}
	got, _ := e.comments.GetComment(e.ctx, first.ID, e.otherID)
	if got.IsPending() || got.ReviewID == nil || *got.ReviewID != rv.ID || !got.CreatedAt.After(first.CreatedAt.Add(-1)) {
		t.Errorf("published comment = %+v, want review_id %d and no pending mark", got, rv.ID)
	}
	if n, _ := e.reviews.PendingCount(e.ctx, e.pullID, e.reviewerID); n != 0 {
		t.Errorf("pending count after submit = %d", n)
	}
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", ""); !errors.Is(err, service.ErrReviewBodyRequired) {
		t.Errorf("second Comment with nothing pending and no summary = %v, want ErrReviewBodyRequired", err)
	}
	var rows int
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM pull_pending_reviews WHERE pull_id=$1`, e.pullID).Scan(&rows)
	if rows != 0 {
		t.Errorf("pending review rows = %d, want none", rows)
	}
}

func TestSubmitReview_CommentOverStandingApproveKeepsItAndPublishes(t *testing.T) {
	e := newPendingEnv(t)
	approved, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "approved", "", "")
	if err != nil {
		t.Fatal(err)
	}
	c := e.pending(t, 0, 3, "after approval")
	rv, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", "")
	if err != nil {
		t.Fatalf("Comment with pending comments and no summary: %v", err)
	}
	if rv.State != model.PRReviewApproved || rv.ID != approved.ID {
		t.Errorf("review = %s id %d, want the standing approve %d", rv.State, rv.ID, approved.ID)
	}
	got, _ := e.comments.GetComment(e.ctx, c.ID, e.otherID)
	if got.ReviewID == nil || *got.ReviewID != approved.ID {
		t.Errorf("comment review_id = %v, want the standing row %d", got.ReviewID, approved.ID)
	}
}

func TestSubmitReview_SummaryRulesWithPendingComments(t *testing.T) {
	e := newPendingEnv(t)
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", ""); !errors.Is(err, service.ErrReviewBodyRequired) {
		t.Errorf("Comment, nothing pending, no summary = %v, want ErrReviewBodyRequired", err)
	}
	e.pending(t, 0, 3, "held")
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "changes_requested", " ", ""); !errors.Is(err, service.ErrReviewBodyRequired) {
		t.Errorf("Request changes without summary = %v, want ErrReviewBodyRequired", err)
	}
	if n, _ := e.reviews.PendingCount(e.ctx, e.pullID, e.reviewerID); n != 1 {
		t.Errorf("a refused submit must keep the pending comments, count = %d", n)
	}
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", ""); err != nil {
		t.Errorf("Comment with pending comments and no summary: %v", err)
	}
}

func TestDiscardPending_RemovesCommentsAndEmptyThreadsButKeepsPublishedOnes(t *testing.T) {
	e := newPendingEnv(t)
	published, err := e.comments.Create(e.ctx, e.owner, e.repo, 1, e.otherID, e.other, 0, "a.go", "right", 3, "published")
	if err != nil {
		t.Fatal(err)
	}
	e.pending(t, published.ThreadID, 0, "pending reply")
	e.pending(t, 0, 9, "pending thread")
	if err := e.reviews.DiscardPending(e.ctx, e.owner, e.repo, 1, e.reviewerID); err != nil {
		t.Fatal(err)
	}
	list, _ := e.comments.ListByPull(e.ctx, e.owner, e.repo, 1, e.reviewerID)
	if len(list) != 1 || list[0].ID != published.ID {
		t.Errorf("comments after discard = %+v, want only the published one", list)
	}
	var threads int
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM pull_review_threads WHERE pull_id=$1`, e.pullID).Scan(&threads)
	if threads != 1 {
		t.Errorf("threads after discard = %d, want 1", threads)
	}
}

func TestSubmitReview_MergedPullAcceptsCommentRejectsVerdict(t *testing.T) {
	e := newPendingEnv(t)
	e.pending(t, 0, 3, "held")
	testutil.Exec(t, e.db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, e.pullID)
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "approved", "", ""); !errors.Is(err, service.ErrVerdictNotOpen) {
		t.Errorf("approve on merged = %v, want ErrVerdictNotOpen", err)
	}
	if _, err := e.reviews.SubmitReview(e.ctx, e.owner, e.repo, 1, e.reviewerID, e.reviewer, "commented", "", ""); err != nil {
		t.Errorf("comment on merged: %v", err)
	}
	if n := e.visible(t, e.otherID); n != 1 {
		t.Errorf("the merged pull's pending comment was not published")
	}
}

func TestDeleteUser_RemovesPendingReviewAndNothingFallsToTheGhost(t *testing.T) {
	env := newRepoDirsEnv(t)
	ctx := context.Background()
	ownerID, owner := env.seedUser(t)
	repoID := env.createWithWiki(t, owner, "theirs")
	pullID := env.seedPull(t, repoID, ownerID)
	reviewerID, reviewer := env.seedUser(t)
	publishedThread := env.insertID(t, `INSERT INTO pull_review_threads (pull_id, repo_id, path, line, started_by_id, started_by_name) VALUES ($1, $2, 'a.go', 1, $3, $4) RETURNING id`, pullID, repoID, ownerID, owner)
	testutil.Exec(t, env.db, `INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body) VALUES ($1, $2, $3, $4, $5, 'kept')`, pullID, repoID, ownerID, owner, publishedThread)
	pendingID := env.insertID(t, `INSERT INTO pull_pending_reviews (pull_id, user_id) VALUES ($1, $2) RETURNING id`, pullID, reviewerID)
	ownThread := env.insertID(t, `INSERT INTO pull_review_threads (pull_id, repo_id, path, line, started_by_id, started_by_name) VALUES ($1, $2, 'b.go', 2, $3, $4) RETURNING id`, pullID, repoID, reviewerID, reviewer)
	for _, th := range []int64{ownThread, publishedThread} {
		testutil.Exec(t, env.db, `INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body, pending_review_id) VALUES ($1, $2, $3, $4, $5, 'held', $6)`, pullID, repoID, reviewerID, reviewer, th, pendingID)
	}

	if err := env.users().DeleteUser(ctx, reviewerID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	ghostID, _ := env.ghost(t)
	var ghostOwned, pendings, threadGone, kept int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM pull_line_comments WHERE author_id=$1`, ghostID).Scan(&ghostOwned)
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM pull_pending_reviews WHERE pull_id=$1`, pullID).Scan(&pendings)
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM pull_review_threads WHERE id=$1`, ownThread).Scan(&threadGone)
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM pull_line_comments WHERE thread_id=$1`, publishedThread).Scan(&kept)
	if ghostOwned != 0 || pendings != 0 || threadGone != 0 || kept != 1 {
		t.Errorf("ghost comments %d, pending reviews %d, emptied thread rows %d, published thread comments %d; want 0, 0, 0, 1",
			ghostOwned, pendings, threadGone, kept)
	}
}
