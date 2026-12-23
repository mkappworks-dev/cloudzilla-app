package service_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type threadFixture struct {
	svc         *service.PullLineCommentService
	code        *service.CodeService
	root        string
	owner, repo string
	ownerID     int64
	pullID      int64
}

func newThreadFixture(t *testing.T, db *sql.DB) threadFixture {
	t.Helper()
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner, repo := "testuser_"+suffix, "testrepo_"+suffix
	repoID := testutil.SeedRepo(t, db, ownerID, owner, suffix)
	var pullID int64
	if err := db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		 VALUES ($1, 1, $2, 'p', 'open', 'feature', 'main') RETURNING id`, repoID, ownerID).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	code := service.NewCodeService(config.GitConfig{ReposRoot: root})
	return threadFixture{
		svc: service.NewPullLineCommentService(store.NewPullLineCommentStore(db), store.NewPullReviewThreadStore(db),
			store.NewPullStore(db), store.NewRepoStore(db), code),
		code:  code,
		root:  root,
		owner: owner, repo: repo, ownerID: ownerID, pullID: pullID,
	}
}

func (f threadFixture) comment(t *testing.T, threadID int64, line int, body string) (commentID, thread int64) {
	t.Helper()
	c, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, threadID, "a.go", "right", 0, line, body)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return c.ID, c.ThreadID
}

func TestPullLineComment_AReplyJoinsItsThreadAndASecondCommentOnTheLineStartsAnother(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newThreadFixture(t, db)

	_, first := f.comment(t, 0, 3, "first")
	_, second := f.comment(t, 0, 3, "second thread, same line")
	replyID, replyThread := f.comment(t, first, 99, "a reply")

	if first == second {
		t.Errorf("a second comment on the line joined thread %d, want a new thread", first)
	}
	if replyThread != first {
		t.Errorf("reply thread = %d, want %d", replyThread, first)
	}
	reply, err := f.svc.GetComment(context.Background(), replyID, f.ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Path != "a.go" || reply.Line != 3 || reply.DiffSide != "right" {
		t.Errorf("a reply takes its thread's position, got %s:%d on %s", reply.Path, reply.Line, reply.DiffSide)
	}
}

func TestPullLineComment_ARepliesThreadMustBelongToThePullRequest(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newThreadFixture(t, db)
	other := newThreadFixture(t, db)
	_, foreign := other.comment(t, 0, 1, "elsewhere")

	_, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, foreign, "", "", 0, 0, "reply")
	if err == nil {
		t.Fatal("a reply to another pull request's thread must be refused")
	}
}

func TestPullLineComment_RefusesAClosedOrMergedPullRequest(t *testing.T) {
	db := testutil.OpenTestDB(t)
	for _, state := range []string{"closed", "merged"} {
		f := newThreadFixture(t, db)
		testutil.Exec(t, db, `UPDATE pull_requests SET state = $2 WHERE id = $1`, f.pullID, state)
		_, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, 0, "a.go", "right", 0, 1, "late")
		if !errors.Is(err, service.ErrPullNotOpen) {
			t.Errorf("%s: err = %v, want ErrPullNotOpen", state, err)
		}
	}
}

func TestPullLineComment_DeletingTheFirstCommentKeepsTheRepliesAndTheLastOneRemovesTheThread(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newThreadFixture(t, db)
	ctx := context.Background()
	firstID, thread := f.comment(t, 0, 3, "first")
	replyID, _ := f.comment(t, thread, 0, "reply")

	gone, err := f.svc.Delete(ctx, f.owner, f.repo, firstID, f.ownerID)
	if err != nil || gone {
		t.Fatalf("delete first = thread deleted %v, %v; want the thread kept", gone, err)
	}
	if _, err := f.svc.GetComment(ctx, replyID, f.ownerID); err != nil {
		t.Errorf("the reply must survive its thread's first comment: %v", err)
	}
	if _, err := f.svc.GetThread(ctx, thread, f.ownerID); err != nil {
		t.Errorf("the thread must survive: %v", err)
	}

	gone, err = f.svc.Delete(ctx, f.owner, f.repo, replyID, f.ownerID)
	if err != nil || !gone {
		t.Fatalf("delete last = thread deleted %v, %v; want the thread gone", gone, err)
	}
	if _, err := f.svc.GetThread(ctx, thread, f.ownerID); err == nil {
		t.Error("the thread must go with its last comment")
	}
}

func TestPullLineComment_ResolveRecordsWhoAndUnresolveClears(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newThreadFixture(t, db)
	ctx := context.Background()
	_, thread := f.comment(t, 0, 3, "first")

	if err := f.svc.Resolve(ctx, thread, f.ownerID, f.owner); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.GetThread(ctx, thread, f.ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Resolved() || got.ResolvedByName != f.owner || got.ResolvedByID == nil || *got.ResolvedByID != f.ownerID {
		t.Errorf("resolved thread = %+v, want it resolved by %s", got, f.owner)
	}
	if err := f.svc.Unresolve(ctx, thread); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.GetThread(ctx, thread, f.ownerID); got.Resolved() || got.ResolvedByName != "" || got.ResolvedByID != nil {
		t.Errorf("unresolved thread = %+v, want no resolver", got)
	}
}

func TestPullLineComment_CreateChecksTheRange(t *testing.T) {
	f := newThreadFixture(t, testutil.OpenTestDB(t))
	for _, tc := range []struct{ start, line, want int }{{0, 5, 0}, {5, 5, 0}, {3, 5, 3}, {1, 500, 1}, {0, 900, 0}} {
		c, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, 0, "a.go", "right", tc.start, tc.line, "note")
		if err != nil || c.StartLine != tc.want || c.Line != tc.line {
			t.Errorf("Create(%d, %d) = %+v, %v; want start %d", tc.start, tc.line, c, err, tc.want)
		}
	}
	for _, tc := range []struct{ start, line int }{{-1, 5}, {6, 5}, {1, 501}} {
		if _, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, 0, "a.go", "right", tc.start, tc.line, "note"); !errors.Is(err, service.ErrLineCommentPosition) {
			t.Errorf("Create(%d, %d) = %v, want ErrLineCommentPosition", tc.start, tc.line, err)
		}
	}
}
