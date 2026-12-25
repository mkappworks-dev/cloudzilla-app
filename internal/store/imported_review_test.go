package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullReviews_ImportedVerdictsNeverCount(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	sfx := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, sfx+"o")
	claimer := testutil.SeedUser(t, db, sfx+"c")
	repo := testutil.SeedRepo(t, db, owner, "testuser_"+sfx+"o", sfx)
	reviews, pulls := store.NewPullReviewStore(db), store.NewPullStore(db)
	pr := &model.PullRequest{RepoID: repo, AuthorID: owner, Title: "t", State: model.PRStateOpen, HeadBranch: "h", BaseBranch: "main"}
	if err := pulls.Create(ctx, pr); err != nil {
		t.Fatal(err)
	}
	var author int64
	if err := db.QueryRow(`INSERT INTO imported_authors (repo_id, host, account_id, login) VALUES ($1, 'h.test', '1', 'octo') RETURNING id`, repo).Scan(&author); err != nil {
		t.Fatal(err)
	}
	check := func(when string, approvals int, blocked bool, state string) {
		t.Helper()
		n, err := reviews.CountApprovals(ctx, pr.ID, "")
		if err != nil || n != approvals {
			t.Errorf("%s: %d approvals, %v; want %d", when, n, err, approvals)
		}
		if ids, err := reviews.ApproverIDs(ctx, pr.ID, ""); err != nil || len(ids) != approvals {
			t.Errorf("%s: approvers %v, %v", when, ids, err)
		}
		if got, err := reviews.HasChangesRequested(ctx, pr.ID); err != nil || got != blocked {
			t.Errorf("%s: changes requested %v, %v; want %v", when, got, err, blocked)
		}
		states, err := pulls.ReviewStates(ctx, []int64{pr.ID}, map[string]store.ReviewRequirement{"main": {Count: 1}})
		if err != nil || states[pr.ID] != state {
			t.Errorf("%s: list badge %q, %v; want %q", when, states[pr.ID], err, state)
		}
	}
	for _, verdict := range []string{"approved", "changes_requested"} {
		testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE pull_id = $1`, pr.ID)
		testutil.Exec(t, db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, imported_author_id, state, submitted_at)
			VALUES ($1, $2, ghost_user_id(), 'octo@h.test', $3, $4, NOW())`, pr.ID, repo, author, verdict)
		check(verdict+" unclaimed", 0, false, "required")
		testutil.Exec(t, db, `UPDATE pull_reviews SET author_id = $2, author_name = 'claimer' WHERE pull_id = $1`, pr.ID, claimer)
		check(verdict+" claimed", 0, false, "required")
	}

	testutil.Exec(t, db, `UPDATE pull_reviews SET state = 'approved' WHERE pull_id = $1`, pr.ID)
	if added, err := reviews.RequestReview(ctx, pr.ID, repo, claimer, "claimer"); err != nil || !added {
		t.Errorf("request after a claim: %v, %v", added, err)
	}
	if list, err := reviews.ListByPull(ctx, pr.ID); err != nil || len(list) != 2 {
		t.Errorf("reviews = %+v, %v; want the imported one and the request", list, err)
	}
	testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE pull_id = $1 AND state = 'requested'`, pr.ID)
	testutil.Exec(t, db, `UPDATE pull_reviews SET author_id = $2 WHERE pull_id = $1`, pr.ID, claimer)

	r := &model.PullReview{PullID: pr.ID, RepoID: repo, AuthorID: claimer, AuthorName: "claimer", State: model.PRReviewCommented, Body: "hm"}
	if err := reviews.Upsert(ctx, r); err != nil || r.State != model.PRReviewCommented {
		t.Errorf("a comment kept the imported verdict: %+v, %v", r, err)
	}
	r.State = model.PRReviewApproved
	if err := reviews.Upsert(ctx, r); err != nil {
		t.Fatal(err)
	}
	check("own review", 1, false, "approved")
	if list, err := reviews.ListByPull(ctx, pr.ID); err != nil || len(list) != 1 || list[0].ImportedAuthor != "" {
		t.Errorf("reviews = %+v, %v; want the claimer's own", list, err)
	}
}
