package store_test

// Integration test for the folded IssueStore.CountsForUser;
// skipped when TEST_DATABASE_DSN is unset.

import (
	"context"
	"fmt"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx" driver
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestIssueStore_CountsForUser(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()

	aliceID, bobID, cleanup := seedTwoUsers(t, ctx, "isscnt")
	defer cleanup()

	suffix := testutil.UniqueSuffix(t)
	repoID := insertRepo(t, ctx, db, aliceID, "alice", "icr_"+suffix)

	mkIssue := func(number int, authorID int64, state string) int64 {
		var id int64
		if err := db.QueryRowContext(ctx,
			`INSERT INTO issues (repo_id, number, author_id, title, body, state)
			 VALUES ($1, $2, $3, $4, '', $5) RETURNING id`,
			repoID, number, authorID, fmt.Sprintf("i%d", number), state,
		).Scan(&id); err != nil {
			t.Fatalf("insert issue %d: %v", number, err)
		}
		return id
	}
	assign := func(issueID int64) {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO issue_assignees (issue_id, user_id) VALUES ($1, $2)`,
			issueID, aliceID,
		); err != nil {
			t.Fatalf("assign issue %d: %v", issueID, err)
		}
	}
	comments := store.NewCommentStore(db)
	mentions := store.NewMentionStore(db)
	mention := func(issueID int64) {
		c := &model.Comment{RepoID: repoID, IssueID: &issueID, AuthorID: bobID, Body: "@alice"}
		if err := comments.Create(ctx, c); err != nil {
			t.Fatalf("create comment on issue %d: %v", issueID, err)
		}
		if err := mentions.Create(ctx, c.ID, aliceID); err != nil {
			t.Fatalf("create mention on issue %d: %v", issueID, err)
		}
	}

	mkIssue(1, aliceID, "open")          // created:open
	mkIssue(2, aliceID, "closed")        // created:closed
	assign(mkIssue(3, bobID, "open"))    // assigned:open
	assign(mkIssue(4, bobID, "closed"))  // assigned:closed
	mention(mkIssue(5, bobID, "open"))   // mentioned:open
	mention(mkIssue(6, bobID, "closed")) // mentioned:closed

	// Alice only reads bob's repo, so its private issue counts nowhere.
	bobRepo := insertRepo(t, ctx, db, bobID, "bob", "icrb_"+suffix)
	var hidden int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO issues (repo_id, number, author_id, title, body, state, visibility)
		 VALUES ($1, 1, $2, 'hidden', '', 'open', 'private') RETURNING id`, bobRepo, bobID).Scan(&hidden); err != nil {
		t.Fatalf("insert private issue: %v", err)
	}
	assign(hidden)

	got, err := store.NewIssueStore(db).CountsForUser(ctx, aliceID)
	if err != nil {
		t.Fatalf("CountsForUser: %v", err)
	}
	want := map[string]int{
		"created:open": 1, "created:closed": 1,
		"assigned:open": 1, "assigned:closed": 1,
		"mentioned:open": 1, "mentioned:closed": 1,
		"all:open": 3, "all:closed": 3,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("CountsForUser[%q] = %d, want %d", k, got[k], v)
		}
	}

	issues := store.NewIssueStore(db)
	open, err := issues.ListOpenAssignedToUser(ctx, aliceID)
	if err != nil || len(open) != 1 || open[0].ID == hidden {
		t.Errorf("ListOpenAssignedToUser = %+v, %v; want only the issue alice can see", open, err)
	}
	assigned, err := issues.ListForUser(ctx, aliceID, "assigned", "open")
	if err != nil || len(assigned) != 1 || assigned[0].ID == hidden {
		t.Errorf("ListForUser = %+v, %v; want only the issue alice can see", assigned, err)
	}
	if byID, err := issues.ListByIDs(ctx, aliceID, []int64{hidden}, "open"); err != nil || len(byID) != 0 {
		t.Errorf("ListByIDs = %+v, %v; want none", byID, err)
	}
	if n, err := issues.CountOpenAssignedTo(ctx, aliceID); err != nil || n != 1 {
		t.Errorf("CountOpenAssignedTo = %d, %v; want 1", n, err)
	}
}
