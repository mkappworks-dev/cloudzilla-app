package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestLabelStore_AddToIssue_ThenListByIssue(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	ls := store.NewLabelStore(db)

	label := &model.Label{RepoID: repoID, Name: "testlabel", Color: "#000000"}
	if err := ls.Create(context.Background(), label); err != nil {
		t.Fatalf("Create label: %v", err)
	}

	is := store.NewIssueStore(db)
	issue := &model.Issue{RepoID: repoID, AuthorID: ownerID, Title: "Issue", State: model.IssueStateOpen, Visibility: "public"}
	if err := is.Create(context.Background(), issue); err != nil {
		t.Fatalf("Create issue: %v", err)
	}

	if err := ls.AddToIssue(context.Background(), issue.ID, label.ID); err != nil {
		t.Fatalf("AddToIssue: %v", err)
	}

	issueLabels, err := ls.ListByIssue(context.Background(), issue.ID)
	if err != nil {
		t.Fatalf("ListByIssue: %v", err)
	}
	found := false
	for _, l := range issueLabels {
		if l.ID == label.ID {
			found = true
		}
	}
	if !found {
		t.Error("label must appear in ListByIssue after AddToIssue")
	}
}

func TestLabelStore_RemoveFromIssue(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	ls := store.NewLabelStore(db)

	label := &model.Label{RepoID: repoID, Name: "removeme", Color: "#000000"}
	if err := ls.Create(context.Background(), label); err != nil {
		t.Fatalf("Create label: %v", err)
	}
	is := store.NewIssueStore(db)
	issue := &model.Issue{RepoID: repoID, AuthorID: ownerID, Title: "Issue", State: model.IssueStateOpen, Visibility: "public"}
	if err := is.Create(context.Background(), issue); err != nil {
		t.Fatalf("Create issue: %v", err)
	}

	if err := ls.AddToIssue(context.Background(), issue.ID, label.ID); err != nil {
		t.Fatalf("AddToIssue: %v", err)
	}
	if err := ls.RemoveFromIssue(context.Background(), issue.ID, label.ID); err != nil {
		t.Fatalf("RemoveFromIssue: %v", err)
	}

	issueLabels, _ := ls.ListByIssue(context.Background(), issue.ID)
	for _, l := range issueLabels {
		if l.ID == label.ID {
			t.Error("removed label must not appear in ListByIssue")
		}
	}
}
