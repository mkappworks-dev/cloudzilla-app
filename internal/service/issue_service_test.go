package service_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newIssueSvc(t *testing.T) (*service.IssueService, int64, string) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	repoStore := store.NewRepoStore(db)
	repoSvc := service.NewRepoService(
		repoStore,
		store.NewUserStore(db),
		store.NewOrgStore(db),
		nil,
		nil,
		config.GitConfig{},
	)
	svc := service.NewIssueService(store.NewIssueStore(db), repoStore, store.NewPullStore(db), repoSvc)
	return svc, ownerID, ownerName + "/testrepo_" + suffix
}

func ownerAndRepo(ownerRepo string) (string, string) {
	for i, c := range ownerRepo {
		if c == '/' {
			return ownerRepo[:i], ownerRepo[i+1:]
		}
	}
	return ownerRepo, ""
}

func TestIssueService_Create_PublicIssue(t *testing.T) {
	svc, ownerID, ownerRepo := newIssueSvc(t)
	owner, repo := ownerAndRepo(ownerRepo)

	issue, err := svc.Create(context.Background(), owner, repo, ownerID, "Test Issue", "body", "public")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if issue.ID == 0 {
		t.Error("created issue must have non-zero ID")
	}
	if issue.State != model.IssueStateOpen {
		t.Errorf("new issue must be open, got %q", issue.State)
	}
	if issue.Visibility != "public" {
		t.Errorf("want visibility %q, got %q", "public", issue.Visibility)
	}
}

func TestIssueService_Create_DefaultsToPublic(t *testing.T) {
	svc, ownerID, ownerRepo := newIssueSvc(t)
	owner, repo := ownerAndRepo(ownerRepo)

	issue, err := svc.Create(context.Background(), owner, repo, ownerID, "Default vis", "body", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if issue.Visibility != "public" {
		t.Errorf("empty visibility must default to public, got %q", issue.Visibility)
	}
}

func TestIssueService_Create_PrivateIssue_OwnerAllowed(t *testing.T) {
	svc, ownerID, ownerRepo := newIssueSvc(t)
	owner, repo := ownerAndRepo(ownerRepo)

	issue, err := svc.Create(context.Background(), owner, repo, ownerID, "Private Issue", "body", "private")
	if err != nil {
		t.Fatalf("Create private issue: %v", err)
	}
	if issue.Visibility != "private" {
		t.Errorf("want private visibility, got %q", issue.Visibility)
	}
}

func TestIssueService_Create_UnknownRepo_Error(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoStore := store.NewRepoStore(db)
	repoSvc := service.NewRepoService(repoStore, store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	svc := service.NewIssueService(store.NewIssueStore(db), repoStore, store.NewPullStore(db), repoSvc)

	_, err := svc.Create(context.Background(), "nobody", "nonexistent", ownerID, "title", "body", "public")
	if err == nil {
		t.Error("Create with unknown repo must return an error")
	}
}

func TestIssueService_List_ReturnsCreatedIssue(t *testing.T) {
	svc, ownerID, ownerRepo := newIssueSvc(t)
	owner, repo := ownerAndRepo(ownerRepo)

	_, err := svc.Create(context.Background(), owner, repo, ownerID, "Listed Issue", "body", "public")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	issues, err := svc.List(context.Background(), owner, repo, &ownerID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(issues) == 0 {
		t.Error("List must return at least the issue we just created")
	}
}

func TestIssueService_SetState_CloseAndReopen(t *testing.T) {
	svc, ownerID, ownerRepo := newIssueSvc(t)
	owner, repo := ownerAndRepo(ownerRepo)

	issue, err := svc.Create(context.Background(), owner, repo, ownerID, "State Issue", "body", "public")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	closed, err := svc.SetState(context.Background(), owner, repo, issue.Number, model.IssueStateClosed, ownerID, "owner")
	if err != nil {
		t.Fatalf("SetState closed: %v", err)
	}
	if closed.State != model.IssueStateClosed {
		t.Errorf("want closed, got %q", closed.State)
	}

	reopened, err := svc.SetState(context.Background(), owner, repo, issue.Number, model.IssueStateOpen, ownerID, "owner")
	if err != nil {
		t.Fatalf("SetState reopen: %v", err)
	}
	if reopened.State != model.IssueStateOpen {
		t.Errorf("want open after reopen, got %q", reopened.State)
	}
}
