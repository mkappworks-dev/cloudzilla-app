package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullReads_CountWhatIsNew(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	t.Cleanup(func() { _ = db.Close() })
	aliceID, bobID, cleanup := seedTwoUsers(t, ctx, "reads")
	t.Cleanup(cleanup)
	repoID := testutil.SeedRepo(t, db, aliceID, "alice", testutil.UniqueSuffix(t))
	t0 := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	at := func(minute int) time.Time { return t0.Add(time.Duration(minute) * time.Minute) }
	id := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, query+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return id
	}
	pullID := id(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, created_at) VALUES ($1, 1, $2, 't', 'open', 'h', 'main', $3)`, repoID, aliceID, at(0))
	comment := func(author int64, parent any, minute int) int64 {
		return id(`INSERT INTO comments (repo_id, pull_id, author_id, parent_id, body, created_at) VALUES ($1, $2, $3, $4, 'c', $5)`, repoID, pullID, author, parent, at(minute))
	}
	comments, reads := store.NewCommentStore(db), store.NewPullReadStore(db)
	want := func(name string, viewer int64, n int, firstVisit bool) {
		t.Helper()
		c, err := comments.CountConversations(ctx, pullID, viewer)
		if err != nil || c.New != n || c.FirstVisit != firstVisit {
			t.Errorf("%s: %d new, first visit %v, %v; want %d, %v", name, c.New, c.FirstVisit, err, n, firstVisit)
		}
		if viewer == 0 {
			return
		}
		r, err := reads.List(ctx, viewer, pullID)
		if err != nil {
			t.Fatal(err)
		}
		all, err := comments.ListConversationsByPull(ctx, pullID)
		if err != nil {
			t.Fatal(err)
		}
		inGo := 0
		for _, m := range all {
			root := m.ID
			if m.ParentID != nil {
				root = *m.ParentID
			}
			if m.DeletedAt == nil && r.IsNew(m.AuthorID, m.CreatedAt, r.Comments[root]) {
				inGo++
			}
		}
		if inGo != n || r.Since.IsZero() != firstVisit {
			t.Errorf("%s: ConversationReads finds %d new, since %v", name, inGo, r.Since)
		}
	}

	old := comment(aliceID, nil, 1)
	want("before the first visit", bobID, 0, true)
	want("signed out", 0, 0, false)
	if err := reads.Visit(ctx, bobID, pullID, at(5)); err != nil {
		t.Fatal(err)
	}
	if err := reads.Visit(ctx, bobID, pullID, at(50)); err != nil {
		t.Fatal(err)
	}
	want("first visit", bobID, 0, false)
	comment(bobID, nil, 6)
	want("own comment", bobID, 0, false)
	want("the author starts at the pull request's creation", aliceID, 1, false)
	comment(aliceID, old, 7)
	want("reply", bobID, 1, false)

	see := func(want bool, id int64, minute int) {
		t.Helper()
		if ok, err := reads.SeeComments(ctx, bobID, pullID, id, at(minute)); err != nil || ok != want {
			t.Errorf("SeeComments(%d) = %v, %v; want %v", id, ok, err, want)
		}
	}
	see(true, old, 7)
	want("seen", bobID, 0, false)
	see(true, old, 2)
	want("an older page doesn't unsee", bobID, 0, false)
	testutil.Exec(t, db, `UPDATE comments SET body = 'edited', updated_at = NOW() WHERE pull_id = $1`, pullID)
	want("edit", bobID, 0, false)

	testutil.Exec(t, db, `UPDATE comments SET resolved_at = NOW(), resolved_by_name = 'x' WHERE id = $1`, old)
	reply := comment(aliceID, old, 9)
	want("reply on a resolved conversation", bobID, 1, false)
	testutil.Exec(t, db, `UPDATE comments SET deleted_at = NOW() WHERE id = $1`, reply)
	want("deleted", bobID, 0, false)
	see(false, reply, 9)
}

func TestPullReads_PendingCommentsAreNotNewUntilPublished(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	t.Cleanup(func() { _ = db.Close() })
	aliceID, bobID, cleanup := seedTwoUsers(t, ctx, "pendingreads")
	t.Cleanup(cleanup)
	repoID := testutil.SeedRepo(t, db, aliceID, "alice", testutil.UniqueSuffix(t))
	pr := &model.PullRequest{RepoID: repoID, AuthorID: aliceID, Title: "t", HeadBranch: "h", BaseBranch: "main", State: model.PRStateOpen}
	if err := store.NewPullStore(db).Create(ctx, pr); err != nil {
		t.Fatal(err)
	}
	var threadID int64
	if err := db.QueryRowContext(ctx, `
WITH p AS (INSERT INTO pull_pending_reviews (pull_id, user_id) VALUES ($1, $2) RETURNING id),
     t AS (INSERT INTO pull_review_threads (pull_id, repo_id, path, line, diff_side, started_by_id, started_by_name) VALUES ($1, $3, 'a.go', 1, 'right', $2, 'bob') RETURNING id),
     c AS (INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, body, thread_id, pending_review_id)
           SELECT $1, $3, $2, 'bob', 'c', t.id, p.id FROM p, t)
SELECT id FROM t`, pr.ID, bobID, repoID).Scan(&threadID); err != nil {
		t.Fatal(err)
	}
	comments, reads := store.NewCommentStore(db), store.NewPullReadStore(db)
	newTo := func(viewer int64) int {
		t.Helper()
		c, err := comments.CountConversations(ctx, pr.ID, viewer)
		if err != nil {
			t.Fatal(err)
		}
		return c.New
	}
	if n := newTo(aliceID); n != 0 {
		t.Errorf("%d new while pending, want 0", n)
	}
	if ok, err := reads.SeeThread(ctx, aliceID, pr.ID, threadID, time.Now()); err != nil || ok {
		t.Errorf("SeeThread on a pending thread = %v, %v; want not found", ok, err)
	}
	if _, _, err := store.NewPullReviewStore(db).Submit(ctx, &model.PullReview{PullID: pr.ID, RepoID: repoID, AuthorID: bobID, AuthorName: "bob", State: model.PRReviewCommented}); err != nil {
		t.Fatal(err)
	}
	if n := newTo(aliceID); n != 1 {
		t.Errorf("%d new once published, want 1", n)
	}
	if ok, err := reads.SeeThread(ctx, aliceID, pr.ID, threadID, time.Now().Add(time.Minute)); err != nil || !ok {
		t.Errorf("SeeThread = %v, %v", ok, err)
	}
	if n := newTo(aliceID); n != 0 {
		t.Errorf("%d new once seen, want 0", n)
	}
}
