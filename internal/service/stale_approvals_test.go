package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCheckMerge_ApprovalBeforeAPushStopsCounting(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName, repoName := "testuser_"+suffix, "testrepo_"+suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	reviewerID := testutil.SeedUser(t, db, "rev"+suffix)
	svcs := service.New(store.New(db), &config.Config{Git: config.GitConfig{ReposRoot: t.TempDir()}})

	rule := &model.BranchProtection{RepoID: repoID, Pattern: "main", RequireReviewCount: 1, IgnoreStaleApprovals: true}
	if err := svcs.BranchProtection.Create(ctx, rule); err != nil {
		t.Fatalf("create rule: %v", err)
	}
	first, pushed := strings.Repeat("a", 40), strings.Repeat("b", 40)
	var prID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, head_sha)
		 VALUES ($1, 1, $2, 't', '', 'open', 'feature', 'main', $3) RETURNING id`,
		repoID, ownerID, first).Scan(&prID); err != nil {
		t.Fatalf("seed PR: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE pull_id = $1`, prID)
		testutil.Exec(t, db, `DELETE FROM pull_requests WHERE id = $1`, prID)
	})
	pr := &model.PullRequest{ID: prID, BaseBranch: "main"}
	approve := func() {
		t.Helper()
		if _, err := svcs.PullReview.SubmitReview(ctx, ownerName, repoName, 1, reviewerID, "rev", "approved", "", ""); err != nil {
			t.Fatalf("approve: %v", err)
		}
	}
	counts := func(wantApproved, wantStale int) {
		t.Helper()
		_, approved, stale, err := svcs.PullReview.Counts(ctx, prID, "")
		if err != nil || approved != wantApproved || stale != wantStale {
			t.Errorf("Counts = approved %d, stale %d, %v; want %d, %d", approved, stale, err, wantApproved, wantStale)
		}
	}

	approve()
	if err := svcs.BranchProtection.CheckMerge(ctx, repoID, pr, first, service.MergeBy{}); err != nil {
		t.Fatalf("approved head: CheckMerge = %v, want nil", err)
	}
	counts(1, 0)

	testutil.Exec(t, db, `UPDATE pull_requests SET head_sha = $2 WHERE id = $1`, prID, pushed)
	if err := svcs.BranchProtection.CheckMerge(ctx, repoID, pr, pushed, service.MergeBy{}); !errors.Is(err, service.ErrInsufficientReviews) {
		t.Fatalf("after a push: CheckMerge = %v, want ErrInsufficientReviews", err)
	}
	counts(0, 1)

	approve()
	if err := svcs.BranchProtection.CheckMerge(ctx, repoID, pr, pushed, service.MergeBy{}); err != nil {
		t.Fatalf("re-approved: CheckMerge = %v, want nil", err)
	}
	counts(1, 0)

	rule.IgnoreStaleApprovals = false
	if err := svcs.BranchProtection.Update(ctx, repoID, rule); err != nil {
		t.Fatalf("update rule: %v", err)
	}
	if err := svcs.BranchProtection.CheckMerge(ctx, repoID, pr, strings.Repeat("c", 40), service.MergeBy{}); err != nil {
		t.Errorf("rule without the flag: CheckMerge = %v, want nil", err)
	}
}

func TestSubmitReview_RecordsTheCommitTheReviewerSaw(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName, repoName := "testuser_"+suffix, "testrepo_"+suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	reviewerID := testutil.SeedUser(t, db, "rev"+suffix)
	svcs := service.New(store.New(db), &config.Config{Git: config.GitConfig{ReposRoot: t.TempDir()}})

	seen, head := strings.Repeat("d", 40), strings.Repeat("e", 40)
	var prID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, head_sha)
		 VALUES ($1, 1, $2, 't', '', 'open', 'feature', 'main', $3) RETURNING id`,
		repoID, ownerID, head).Scan(&prID); err != nil {
		t.Fatalf("seed PR: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE pull_id = $1`, prID)
		testutil.Exec(t, db, `DELETE FROM pull_requests WHERE id = $1`, prID)
	})

	r, err := svcs.PullReview.SubmitReview(ctx, ownerName, repoName, 1, reviewerID, "rev", "approved", "", seen)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if r.CommitSHA != seen {
		t.Errorf("CommitSHA = %q, want the %q the reviewer saw, not the head %q", r.CommitSHA, seen, head)
	}

	lastReviewed := func(sha, base string) {
		t.Helper()
		want := model.ReviewedCommit{SHA: sha, BaseSHA: base}
		if got, _, reviewed, err := svcs.PullReview.LastReviewed(ctx, prID, reviewerID); err != nil || !reviewed || got != want {
			t.Errorf("LastReviewed = %+v, %v, %v; want %+v", got, reviewed, err, want)
		}
	}
	lastReviewed(seen, "")
	r, err = svcs.PullReview.SubmitReview(ctx, ownerName, repoName, 1, reviewerID, "rev", "commented", "one more thing", head)
	if err != nil {
		t.Fatalf("comment: %v", err)
	}
	if r.CommitSHA != seen {
		t.Errorf("a comment moved the approval to %q, want %q", r.CommitSHA, seen)
	}
	lastReviewed(head, "")

	moved, movedBase := strings.Repeat("f", 40), strings.Repeat("a", 40)
	if err := store.NewPullReviewStore(db).MoveCommit(ctx, prID, head, moved, movedBase); err != nil {
		t.Fatal(err)
	}
	lastReviewed(moved, movedBase)
	if _, _, reviewed, err := svcs.PullReview.LastReviewed(ctx, prID, ownerID); err != nil || reviewed {
		t.Errorf("without a review: LastReviewed reviewed = %v, %v", reviewed, err)
	}
}
