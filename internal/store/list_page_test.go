package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestIssueStore_ListPage(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	aliceID, bobID, cleanup := seedTwoUsers(t, ctx, "isspage")
	defer cleanup()
	repoID := insertRepo(t, ctx, db, aliceID, "alice", "ipr_"+testutil.UniqueSuffix(t))

	for n := 1; n <= 5; n++ {
		state, visibility := "open", "public"
		switch n {
		case 2, 4:
			state = "closed"
		case 5:
			visibility = "private"
		}
		testutil.Exec(t, db, `INSERT INTO issues (repo_id, number, author_id, title, state, visibility, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, now() + $2::int * interval '1 second')`,
			repoID, n, aliceID, fmt.Sprintf("i%d", n), state, visibility)
	}
	issues := store.NewIssueStore(db)
	numbers := func(viewer *int64, state string, limit, offset int) ([]int, int) {
		t.Helper()
		list, total, err := issues.ListPage(ctx, repoID, viewer, state, limit, offset)
		if err != nil {
			t.Fatalf("ListPage(%q, %d, %d): %v", state, limit, offset, err)
		}
		var out []int
		for _, i := range list {
			out = append(out, i.Number)
		}
		return out, total
	}
	eq := func(got, want []int) bool { return fmt.Sprint(got) == fmt.Sprint(want) }

	if got, total := numbers(&aliceID, "", 2, 0); !eq(got, []int{5, 4}) || total != 5 {
		t.Errorf("first page for the owner = %v of %d, want [5 4] of 5", got, total)
	}
	if got, total := numbers(&aliceID, "", 2, 4); !eq(got, []int{1}) || total != 5 {
		t.Errorf("last page = %v of %d, want [1] of 5", got, total)
	}
	if got, total := numbers(&aliceID, "", 2, 10); len(got) != 0 || total != 5 {
		t.Errorf("past the end = %v of %d, want none of 5", got, total)
	}
	if got, total := numbers(&aliceID, "closed", 10, 0); !eq(got, []int{4, 2}) || total != 2 {
		t.Errorf("closed = %v of %d, want [4 2] of 2", got, total)
	}
	if got, total := numbers(&bobID, "open", 10, 0); !eq(got, []int{3, 1}) || total != 2 {
		t.Errorf("open for a stranger = %v of %d, want [3 1] of 2 (the private issue is hidden)", got, total)
	}
	if got, total := numbers(nil, "", 10, 0); !eq(got, []int{4, 3, 2, 1}) || total != 4 {
		t.Errorf("anonymous = %v of %d, want [4 3 2 1] of 4", got, total)
	}
}

func TestPullStore_ListPage(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	aliceID, _, cleanup := seedTwoUsers(t, ctx, "pullpage")
	defer cleanup()
	repoID := insertRepo(t, ctx, db, aliceID, "alice", "ppr_"+testutil.UniqueSuffix(t))

	for n, state := range []string{"open", "closed", "merged", "open", "open"} {
		testutil.Exec(t, db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, is_draft)
			VALUES ($1, $2, $3, $4, $5, $6, 'main', $2::int = 5)`,
			repoID, n+1, aliceID, fmt.Sprintf("p%d", n+1), state, fmt.Sprintf("h%d", n+1))
	}
	pulls := store.NewPullStore(db)
	numbers := func(state string, limit, offset int) ([]int, int) {
		t.Helper()
		list, total, err := pulls.ListPage(ctx, repoID, store.PullSight{All: true}, state, limit, offset)
		if err != nil {
			t.Fatalf("ListPage(%q, %d, %d): %v", state, limit, offset, err)
		}
		var out []int
		for _, p := range list {
			out = append(out, p.Number)
		}
		return out, total
	}
	eq := func(got, want []int) bool { return fmt.Sprint(got) == fmt.Sprint(want) }

	if got, total := numbers("", 2, 0); !eq(got, []int{5, 4}) || total != 5 {
		t.Errorf("first page = %v of %d, want [5 4] of 5", got, total)
	}
	if got, total := numbers("", 2, 4); !eq(got, []int{1}) || total != 5 {
		t.Errorf("last page = %v of %d, want [1] of 5", got, total)
	}
	if got, total := numbers("", 2, 10); len(got) != 0 || total != 5 {
		t.Errorf("past the end = %v of %d, want none of 5", got, total)
	}
	if got, total := numbers("open", 10, 0); !eq(got, []int{5, 4, 1}) || total != 3 {
		t.Errorf("open = %v of %d, want [5 4 1] of 3 (a draft is open)", got, total)
	}
	if got, total := numbers("closed", 10, 0); !eq(got, []int{2}) || total != 1 {
		t.Errorf("closed = %v of %d, want [2] of 1", got, total)
	}
	if got, total := numbers("merged", 10, 0); !eq(got, []int{3}) || total != 1 {
		t.Errorf("merged = %v of %d, want [3] of 1", got, total)
	}
}
