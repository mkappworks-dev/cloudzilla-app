package store_test

import (
	"context"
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

	if err := cs.Delete(context.Background(), c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := cs.GetByID(context.Background(), c.ID)
	if err == nil {
		t.Error("GetByID must return an error after the comment is deleted")
	}
}
