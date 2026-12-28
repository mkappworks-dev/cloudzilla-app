package service_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var anchorAuthor = service.GitAuthor{Name: "Tester", Email: "tester@example.com"}

type anchorFixture struct {
	threadFixture
	t  *testing.T
	pr *model.PullRequest
}

func newAnchorFixture(t *testing.T, db *sql.DB) anchorFixture {
	t.Helper()
	f := anchorFixture{threadFixture: newThreadFixture(t, db), t: t}
	if _, err := gogit.PlainInit(f.gitDir(), true); err != nil {
		t.Fatal(err)
	}
	f.commit("main", "base.txt", "l1\nl2\nl3\n")
	if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner, f.repo), "feature", "main"); err != nil {
		t.Fatal(err)
	}
	f.pr = &model.PullRequest{ID: f.pullID, Number: 1, State: model.PRStateOpen, HeadBranch: "feature", BaseBranch: "main"}
	return f
}

func (f anchorFixture) gitDir() string {
	return filepath.Join(f.root, f.owner, f.repo+".git")
}

func (f anchorFixture) commit(branch, path, content string) {
	f.t.Helper()
	if _, err := f.code.CommitFile(context.Background(), service.FullViewOf(f.owner, f.repo), branch, path, []byte(content), anchorAuthor, "Edit "+path); err != nil {
		f.t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
}

func (f anchorFixture) reload() model.PullReviewThread {
	f.t.Helper()
	diff, err := f.code.GetPullDiff(context.Background(), service.FullViewOf(f.owner, f.repo), "main", "feature")
	if err != nil {
		f.t.Fatal(err)
	}
	threads, err := f.svc.Reanchor(context.Background(), f.owner, f.repo, f.pr, diff.Files, f.ownerID)
	if err != nil || len(threads) != 1 {
		f.t.Fatalf("Reanchor = %d threads, %v; want 1", len(threads), err)
	}
	return threads[0]
}

func (f anchorFixture) start(path, side string, line int) {
	f.t.Helper()
	if _, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, 0, path, side, 0, line, "note"); err != nil {
		f.t.Fatal(err)
	}
}

func TestReanchor_APushInsertingLinesAboveMovesTheThreadAndAnEditOutdatesItForGood(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "f.txt", "one\ntwo\nthree\n")
	f.start("f.txt", "right", 2)

	if got := f.reload(); got.Line != 2 || got.OutdatedAt != nil || got.AnchorBlob == "" {
		t.Fatalf("a new thread = line %d, outdated %v, anchor %q; want line 2 anchored", got.Line, got.OutdatedAt, got.AnchorBlob)
	}

	f.commit("feature", "f.txt", "new\none\ntwo\nthree\n")
	if got := f.reload(); got.Line != 3 || got.OutdatedAt != nil {
		t.Errorf("after inserting above, thread = line %d, outdated %v; want line 3, current", got.Line, got.OutdatedAt)
	}

	f.commit("feature", "f.txt", "new\none\nTWO\nthree\n")
	if got := f.reload(); got.OutdatedAt == nil {
		t.Fatal("after editing its line the thread must be Outdated")
	}

	f.commit("feature", "f.txt", "new\none\ntwo\nthree\n")
	if got := f.reload(); got.OutdatedAt == nil || got.Line != 3 {
		t.Errorf("restoring the line brought the thread back: line %d, outdated %v", got.Line, got.OutdatedAt)
	}
}

func TestReanchor_AThreadOnAFileLeftOutOfTheDiffIsOutdated(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "base.txt", "l1\nl2\nl3\nl4\n")
	f.start("base.txt", "right", 4)
	f.commit("feature", "base.txt", "l1\nl2\nl3\n")

	if got := f.reload(); got.OutdatedAt == nil {
		t.Error("a thread on a file the pull request no longer touches must be Outdated")
	}
}

func TestReanchor_AMigratedThreadTakesTheCurrentBlobWithoutMoving(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newAnchorFixture(t, db)
	f.commit("feature", "f.txt", "one\ntwo\nthree\n")
	f.start("f.txt", "right", 3)
	testutil.Exec(t, db, `UPDATE pull_review_threads SET anchor_blob = '' WHERE pull_id = $1`, f.pullID)
	f.commit("feature", "f.txt", "new\none\ntwo\nthree\n")

	if got := f.reload(); got.Line != 3 || got.AnchorBlob == "" || got.OutdatedAt != nil {
		t.Errorf("migrated thread = line %d, anchor %q, outdated %v; want it kept at 3 and anchored", got.Line, got.AnchorBlob, got.OutdatedAt)
	}
}

func TestReanchor_ALeftThreadFollowsTheMergeBaseWhenBaseMovesAndTheBranchIsRebased(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "base.txt", "l1\nl2\nl3\nl4\n")
	f.start("base.txt", "left", 3)
	if got := f.reload(); got.Line != 3 || got.AnchorBlob == "" {
		t.Fatalf("new left thread = line %d, anchor %q", got.Line, got.AnchorBlob)
	}

	// Rebase feature onto the moved main: a force push that changes the merge base.
	f.commit("main", "base.txt", "l0\nl1\nl2\nl3\n")
	if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner, f.repo), "rebased", "main"); err != nil {
		t.Fatal(err)
	}
	f.commit("rebased", "base.txt", "l0\nl1\nl2\nl3\nl4\n")
	repo, err := gogit.PlainOpen(f.gitDir())
	if err != nil {
		t.Fatal(err)
	}
	rebased, err := repo.Reference(plumbing.NewBranchReferenceName("rebased"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("feature"), rebased.Hash())); err != nil {
		t.Fatal(err)
	}

	if got := f.reload(); got.Line != 4 || got.OutdatedAt != nil {
		t.Errorf("after the merge base moved, left thread = line %d, outdated %v; want line 4", got.Line, got.OutdatedAt)
	}
}

func TestReanchor_LeavesAMergedPullRequestsThreadsAlone(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "f.txt", "one\ntwo\n")
	f.start("f.txt", "right", 2)
	f.commit("feature", "f.txt", "one\nTWO\n")
	f.pr.State = model.PRStateMerged

	if got := f.reload(); got.OutdatedAt != nil || got.Line != 2 {
		t.Errorf("a merged pull request's thread changed: line %d, outdated %v", got.Line, got.OutdatedAt)
	}
}

func TestCheckApplicable_RefusesAnOutdatedOrStaleThread(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newAnchorFixture(t, db)
	f.commit("feature", "f.txt", "one\ntwo\n")
	f.start("f.txt", "right", 2)
	thread := f.reload()
	check := func() error {
		return f.svc.CheckApplicable(context.Background(), f.owner, f.repo, f.pr, thread.ID, f.ownerID)
	}

	if err := check(); err != nil {
		t.Fatalf("a current thread: %v", err)
	}
	f.commit("feature", "f.txt", "zero\none\ntwo\n")
	if err := check(); err != service.ErrThreadStale {
		t.Errorf("after a push, err = %v, want ErrThreadStale", err)
	}
	f.reload()
	if err := check(); err != nil {
		t.Errorf("after reloading the Files tab: %v", err)
	}
	testutil.Exec(t, db, `UPDATE pull_review_threads SET outdated_at = NOW() WHERE id = $1`, thread.ID)
	if err := check(); err != service.ErrThreadOutdated {
		t.Errorf("an outdated thread, err = %v, want ErrThreadOutdated", err)
	}
}

func TestThreadSnippets_AnOutdatedThreadKeepsTheCodeItWasWrittenAbout(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "f.txt", "1\n2\n3\n4\n5\n6\n")
	f.start("f.txt", "right", 5)
	f.commit("feature", "f.txt", "1\n2\n3\n4\nFIVE\n6\n")
	thread := f.reload()
	if thread.OutdatedAt == nil {
		t.Fatal("the thread must be Outdated")
	}

	unreadable := model.PullReviewThread{ID: 999, Path: "f.txt", Line: 1, AnchorBlob: "0123456789012345678901234567890123456789"}
	unanchored := model.PullReviewThread{ID: 998, Path: "f.txt", DiffSide: "right", Line: 1}
	got := f.code.ThreadSnippets(context.Background(), service.FullViewOf(f.owner, f.repo), f.pr, []model.PullReviewThread{thread, unreadable, unanchored})
	var text string
	for _, l := range got[thread.ID] {
		text += l.Text
	}
	if text != "2345" || len(got) != 2 || len(got[998]) != 1 {
		t.Errorf("snippets = %+v, want lines 2 to 5 as written, line 1 for the unanchored thread and nothing for the unreadable blob", got)
	}
}

func TestReanchor_ARangeKeepsItsLengthWhenItMoves(t *testing.T) {
	f := newAnchorFixture(t, testutil.OpenTestDB(t))
	f.commit("feature", "f.txt", "one\ntwo\nthree\nfour\n")
	if _, err := f.svc.Create(context.Background(), f.owner, f.repo, 1, f.ownerID, f.owner, 0, "f.txt", "right", 2, 3, "note"); err != nil {
		t.Fatal(err)
	}
	f.commit("feature", "f.txt", "new\none\ntwo\nthree\nfour\n")
	thread := f.reload()
	if thread.StartLine != 3 || thread.Line != 4 || thread.OutdatedAt != nil {
		t.Errorf("thread = lines %d-%d, outdated %v; want 3-4, current", thread.StartLine, thread.Line, thread.OutdatedAt)
	}
	got := f.code.ThreadSnippets(context.Background(), service.FullViewOf(f.owner, f.repo), f.pr, []model.PullReviewThread{thread})[thread.ID]
	if len(got) != 2 || got[0].Num != 3 || got[1].Text != "three" {
		t.Errorf("snippet = %+v, want lines 3 and 4 alone", got)
	}
}
