package service

import (
	"context"
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var (
	adaAuthor = GitAuthor{Name: "Ada", Email: "ada@example.com"}
	bobAuthor = GitAuthor{Name: "Bob", Email: "bob@example.com"}
)

func (r *pullRepo) commitAs(t *testing.T, author GitAuthor, branch, path, content string) {
	t.Helper()
	if _, err := r.svc.CommitFile(context.Background(), FullViewOf("alice", "pulls"), branch, path, []byte(content), author, "Add "+path); err != nil {
		t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
}

func (r *pullRepo) rebase(t *testing.T) (plumbing.Hash, error) {
	t.Helper()
	return r.svc.RebaseMergePullRequest(context.Background(), FullViewOf("alice", "pulls"), "main", "feature", branchTip(t, r.repo, "feature"))
}

func TestRebaseMerge_ReplaysCommitsLinearlyKeepingAuthors(t *testing.T) {
	t.Parallel()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	if err := r.svc.CreateBranch(context.Background(), FullViewOf("alice", "pulls"), "feature", "main"); err != nil {
		t.Fatal(err)
	}
	r.commitAs(t, adaAuthor, "feature", "f1.txt", "1\n")
	r.commitAs(t, bobAuthor, "feature", "f2.txt", "2\n")
	r.commit(t, "main", "b.txt", "b\n")
	oldMain := branchTip(t, r.repo, "main")
	featureTip := branchTip(t, r.repo, "feature")

	got, err := r.rebase(t)
	if err != nil {
		t.Fatalf("RebaseMergePullRequest: %v", err)
	}
	if tip := branchTip(t, r.repo, "main"); got != tip {
		t.Errorf("returned %s, want main's tip %s", got, tip)
	}

	newMain, err := r.repo.CommitObject(branchTip(t, r.repo, "main"))
	if err != nil {
		t.Fatal(err)
	}
	second := newMain
	first, err := second.Parent(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.ParentHashes) != 1 || len(first.ParentHashes) != 1 || first.ParentHashes[0] != oldMain {
		t.Fatalf("history is not two commits on %s: %v then %v", oldMain, first.ParentHashes, second.ParentHashes)
	}
	for _, c := range []struct {
		commit *object.Commit
		author GitAuthor
		msg    string
	}{{first, adaAuthor, "Add f1.txt"}, {second, bobAuthor, "Add f2.txt"}} {
		if c.commit.Author.Name != c.author.Name || c.commit.Author.Email != c.author.Email || c.commit.Message != c.msg {
			t.Errorf("commit %s = %s <%s> %q, want %s <%s> %q", c.commit.Hash, c.commit.Author.Name, c.commit.Author.Email, c.commit.Message, c.author.Name, c.author.Email, c.msg)
		}
		if c.commit.Committer.Name != "Cloudzilla" {
			t.Errorf("committer of %s = %s, want the instance", c.commit.Hash, c.commit.Committer.Name)
		}
	}
	for _, f := range []string{"a.txt", "b.txt", "f1.txt", "f2.txt"} {
		if _, err := newMain.File(f); err != nil {
			t.Errorf("rebased tip lacks %s: %v", f, err)
		}
	}
	if got := branchTip(t, r.repo, "feature"); got != featureTip {
		t.Errorf("feature moved to %s, want it left at %s", got, featureTip)
	}
}

func TestRebaseMerge_ConflictWritesNothing(t *testing.T) {
	t.Parallel()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	if err := r.svc.CreateBranch(context.Background(), FullViewOf("alice", "pulls"), "feature", "main"); err != nil {
		t.Fatal(err)
	}
	r.commit(t, "feature", "ok.txt", "ok\n")
	r.commit(t, "feature", "a.txt", "feature\n")
	r.commit(t, "main", "a.txt", "main\n")
	before := branchTip(t, r.repo, "main")

	_, err := r.rebase(t)
	if err == nil || err.Error() != "cannot merge: conflicting changes in both branches" {
		t.Fatalf("err = %v, want the conflict error", err)
	}
	if got := branchTip(t, r.repo, "main"); got != before {
		t.Errorf("main = %s, want it left at %s", got, before)
	}
}

func TestRebaseMerge_RefusesAMergeCommitInTheRange(t *testing.T) {
	t.Parallel()
	r := newDivergedPull(t)
	r.mergeMainIntoFeature(t)
	before := branchTip(t, r.repo, "main")

	if _, err := r.rebase(t); !errors.Is(err, ErrRebaseMergeCommit) {
		t.Fatalf("err = %v, want ErrRebaseMergeCommit", err)
	}
	if got := branchTip(t, r.repo, "main"); got != before {
		t.Errorf("main = %s, want it left at %s", got, before)
	}
}

func TestRebaseMerge_HeadMovedSinceCheck(t *testing.T) {
	t.Parallel()
	r := newTipTestRepo(t)
	setBranch(t, r.repo, "feature", r.featurePushed)

	_, err := r.svc.RebaseMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", r.featureTip)
	if !errors.Is(err, ErrRefMoved) {
		t.Errorf("err = %v, want ErrRefMoved", err)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

func TestRebaseMerge_BaseMovedMidMerge(t *testing.T) {
	t.Parallel()
	r := newTipTestRepo(t)
	var err error
	testutilPush(t, r, func() {
		_, err = r.svc.RebaseMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", r.featureTip)
	})
	if !errors.Is(err, ErrRefMoved) {
		t.Errorf("err = %v, want ErrRefMoved", err)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainPushed {
		t.Errorf("main = %s, want pushed commit %s", got, r.mainPushed)
	}
}

func testutilPush(t *testing.T, r *tipTestRepo, run func()) {
	t.Helper()
	testutil.PushDuringCommit(t, r.gitDir, plumbing.NewBranchReferenceName("main"), r.mainTip, r.mainPushed, run)
}
