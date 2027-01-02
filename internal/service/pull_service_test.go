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

func newPullSvc(t *testing.T) (*service.PullService, int64, string, string) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	svc := service.NewPullService(store.NewPullStore(db), store.NewRepoStore(db), repoSvc).
		WithCIDeps(codeWithBranches(t, ownerName, repoName, "draft-feature", "feature", "feature-close", "feature-list", "feature-merge"), nil, nil, nil, nil, nil)
	return svc, ownerID, ownerName, repoName
}

func TestPullService_Create_AssignsID(t *testing.T) {
	svc, ownerID, ownerName, repoName := newPullSvc(t)

	pr, err := svc.Create(context.Background(), ownerName, repoName, ownerID,
		"Test PR", "body", "feature", "main", false, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pr.ID == 0 {
		t.Error("created PR must have non-zero ID")
	}
	if pr.State != model.PRStateOpen {
		t.Errorf("new PR must be open, got %q", pr.State)
	}
}

func TestPullService_Create_DraftPR(t *testing.T) {
	svc, ownerID, ownerName, repoName := newPullSvc(t)

	pr, err := svc.Create(context.Background(), ownerName, repoName, ownerID,
		"Draft PR", "body", "draft-feature", "main", true, nil)
	if err != nil {
		t.Fatalf("Create draft: %v", err)
	}
	if !pr.IsDraft {
		t.Error("PR created as draft must have IsDraft=true")
	}
}

func TestPullService_Create_UnknownRepo_Error(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	svc := service.NewPullService(store.NewPullStore(db), store.NewRepoStore(db), repoSvc)

	_, err := svc.Create(context.Background(), "nobody", "nonexistent", ownerID,
		"title", "body", "feature", "main", false, nil)
	if err == nil {
		t.Error("Create with unknown repo must return an error")
	}
}

func TestPullService_List_ReturnsCreatedPR(t *testing.T) {
	svc, ownerID, ownerName, repoName := newPullSvc(t)

	_, err := svc.Create(context.Background(), ownerName, repoName, ownerID,
		"Listed PR", "body", "feature-list", "main", false, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	prs, err := svc.List(context.Background(), service.FullViewOf(ownerName, repoName))
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(prs) == 0 {
		t.Error("List must return at least the PR we just created")
	}
}

func TestPullService_SetState_Close(t *testing.T) {
	svc, ownerID, ownerName, repoName := newPullSvc(t)

	pr, err := svc.Create(context.Background(), ownerName, repoName, ownerID,
		"Closeable PR", "body", "feature-close", "main", false, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	closed, err := svc.SetState(context.Background(), ownerName, repoName, pr.Number, model.PRStateClosed, ownerID)
	if err != nil {
		t.Fatalf("SetState closed: %v", err)
	}
	if closed.State != model.PRStateClosed {
		t.Errorf("want closed state, got %q", closed.State)
	}
}

func TestPullService_SetState_MergedCannotBeUpdated(t *testing.T) {
	svc, ownerID, ownerName, repoName := newPullSvc(t)

	pr, err := svc.Create(context.Background(), ownerName, repoName, ownerID,
		"Merge-lock PR", "body", "feature-merge", "main", false, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := svc.SetState(context.Background(), ownerName, repoName, pr.Number, model.PRStateMerged, ownerID); err != nil {
		t.Fatalf("SetState merged: %v", err)
	}

	_, err = svc.SetState(context.Background(), ownerName, repoName, pr.Number, model.PRStateOpen, ownerID)
	if err == nil {
		t.Error("SetState must fail when PR is already merged")
	}
}
