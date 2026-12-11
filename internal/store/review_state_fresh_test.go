package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReviewStates_FreshOnlyCountsHeadApprovals(t *testing.T) {
	db := openStoreDB(t)
	ctx := context.Background()
	pullID, repoID := seedPull(t, db)
	testutil.Exec(t, db, `UPDATE pull_requests SET base_branch = 'main', head_sha = 'new' WHERE id = $1`, pullID)
	reviewer := testutil.SeedUser(t, db, "fresh"+testutil.UniqueSuffix(t))
	testutil.Exec(t, db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, state, commit_sha) VALUES ($1, $2, $3, 'approved', 'old')`,
		pullID, repoID, reviewer)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE pull_id = $1`, pullID) })

	s := store.NewPullStore(db)
	for _, tc := range []struct {
		req  store.ReviewRequirement
		want string
	}{
		{store.ReviewRequirement{Count: 1}, "approved"},
		{store.ReviewRequirement{Count: 1, FreshOnly: true}, "required"},
	} {
		got, err := s.ReviewStates(ctx, []int64{pullID}, map[string]store.ReviewRequirement{"main": tc.req})
		if err != nil || got[pullID] != tc.want {
			t.Errorf("%+v: state = %q, %v; want %q", tc.req, got[pullID], err, tc.want)
		}
	}
	got, err := s.ReviewStates(ctx, []int64{pullID}, nil)
	if err != nil || got[pullID] != "approved" {
		t.Errorf("no requirements: state = %q, %v; want approved", got[pullID], err)
	}
}
