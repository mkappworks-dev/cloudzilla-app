package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func seedCommentDeps(t *testing.T) (*store.CommentStore, int64, int64, int64) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)

	issueStore := store.NewIssueStore(db)
	issue := &model.Issue{
		RepoID:     repoID,
		AuthorID:   ownerID,
		Title:      "Parent issue",
		State:      model.IssueStateOpen,
		Visibility: "public",
	}
	if err := issueStore.Create(context.Background(), issue); err != nil {
		t.Fatalf("seed issue: %v", err)
	}
	return store.NewCommentStore(db), issue.ID, ownerID, repoID
}

func TestCommentStore_Create_AssignsID(t *testing.T) {
	cs, issueID, authorID, repoID := seedCommentDeps(t)

	c := &model.Comment{
		RepoID:     repoID,
		IssueID:    &issueID,
		AuthorID:   authorID,
		AuthorName: "tester",
		Body:       "hello world",
	}
	if err := cs.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.ID == 0 {
		t.Error("Create must assign a non-zero ID")
	}
}

func TestCommentStore_GetByID_ReturnsCorrectComment(t *testing.T) {
	cs, issueID, authorID, repoID := seedCommentDeps(t)

	c := &model.Comment{RepoID: repoID, IssueID: &issueID, AuthorID: authorID, AuthorName: "tester", Body: "findable"}
	if err := cs.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	found, err := cs.GetByID(context.Background(), c.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if found.Body != "findable" {
		t.Errorf("want body %q, got %q", "findable", found.Body)
	}
}

func TestCommentStore_GetByID_Unknown_Error(t *testing.T) {
	cs, _, _, _ := seedCommentDeps(t)

	_, err := cs.GetByID(context.Background(), 9_999_999)
	if err == nil {
		t.Error("GetByID must return an error for an unknown comment ID")
	}
}

func TestCommentStore_Update_ChangesBody(t *testing.T) {
	cs, issueID, authorID, repoID := seedCommentDeps(t)

	c := &model.Comment{RepoID: repoID, IssueID: &issueID, AuthorID: authorID, AuthorName: "tester", Body: "original"}
	if err := cs.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	updated, err := cs.Update(context.Background(), c.ID, "updated body")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Body != "updated body" {
		t.Errorf("want body %q, got %q", "updated body", updated.Body)
	}
}

func TestCommentStore_ListByIssue_ReturnsComments(t *testing.T) {
	cs, issueID, authorID, repoID := seedCommentDeps(t)

	c := &model.Comment{RepoID: repoID, IssueID: &issueID, AuthorID: authorID, AuthorName: "tester", Body: "listed"}
	if err := cs.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	comments, err := cs.ListByIssue(context.Background(), issueID)
	if err != nil {
		t.Fatalf("ListByIssue: %v", err)
	}
	if len(comments) == 0 {
		t.Error("ListByIssue must return at least the comment we created")
	}
}

func TestCommentStore_Delete_RemovesRow(t *testing.T) {
	cs, issueID, authorID, repoID := seedCommentDeps(t)

	c := &model.Comment{RepoID: repoID, IssueID: &issueID, AuthorID: authorID, AuthorName: "tester", Body: "bye"}
	if err := cs.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := cs.Delete(context.Background(), c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := cs.GetByID(context.Background(), c.ID)
	if err == nil {
		t.Error("GetByID must return an error after the comment is deleted")
	}
}

func TestDeletedComments_LeaveTheSortAndTheExport(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	author := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, author, "testuser_"+suffix, suffix)
	cs := store.NewCommentStore(db)
	comment := func(pullID int64, parent *int64, body string) int64 {
		c := &model.Comment{RepoID: repoID, PullID: &pullID, ParentID: parent, AuthorID: author, AuthorName: "tester", Body: body}
		if err := cs.Create(ctx, c); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	var pulls [2]int64
	for i := range pulls {
		if err := db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
			VALUES ($1, $2, $3, 'p', 'open', 'f', 'main') RETURNING id`, repoID, i+1, author).Scan(&pulls[i]); err != nil {
			t.Fatal(err)
		}
	}
	first := comment(pulls[1], nil, "deleted-first")
	comment(pulls[1], &first, "its reply")
	comment(pulls[0], nil, "one")
	comment(pulls[0], nil, "two")
	if _, err := cs.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}

	got, _, err := store.NewPullStore(db).ListFiltered(ctx, repoID, store.PullSight{All: true}, store.ListFilter{Sort: "comments"})
	if err != nil || len(got) != 2 || got[0].Number != 1 {
		t.Errorf("sort:comments = %+v (%v); want #1, with two live comments to #2's one", got, err)
	}
	var exported []string
	err = store.NewExportStore(db).EachComment(ctx, author, func(c store.ExportComment) error {
		exported = append(exported, c.Body)
		return nil
	})
	if err != nil || len(exported) != 3 {
		t.Errorf("exported %q (%v), want the three live comments", exported, err)
	}
}

func TestReviewSummaries_AreExportedOnce(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	author := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, author, "testuser_"+suffix, suffix)
	var pullID int64
	if err := db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 1, $2, 'p', 'open', 'f', 'main') RETURNING id`, repoID, author).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	for _, r := range []model.PullReview{{State: model.PRReviewChangesRequested, Body: "older"}, {State: model.PRReviewApproved, Body: "latest"}} {
		r.PullID, r.RepoID, r.AuthorID = pullID, repoID, author
		if _, _, err := store.NewPullReviewStore(db).Submit(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	export := store.NewExportStore(db)
	var got []string
	if err := export.EachComment(ctx, author, func(c store.ExportComment) error { got = append(got, "comment "+c.Body); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := export.EachReview(ctx, author, func(r store.ExportReview) error { got = append(got, "review "+r.Body); return nil }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"comment older", "review latest"}; !slices.Equal(got, want) {
		t.Errorf("exported %q, want %q", got, want)
	}
}
