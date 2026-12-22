package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRepoStore_GetByOwnerName_ReturnsRepo(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	s := store.NewRepoStore(db)
	repo, err := s.GetByOwnerName(context.Background(), ownerName, "testrepo_"+suffix)
	if err != nil {
		t.Fatalf("GetByOwnerName: %v", err)
	}
	if repo.ID != repoID {
		t.Errorf("want repo ID %d, got %d", repoID, repo.ID)
	}
	if repo.OwnerID != ownerID {
		t.Errorf("want OwnerID %d, got %d", ownerID, repo.OwnerID)
	}
}

func TestRepoStore_GetByOwnerName_UnknownRepo_Error(t *testing.T) {
	db := openStoreDB(t)
	s := store.NewRepoStore(db)
	_, err := s.GetByOwnerName(context.Background(), "nobody", "nonexistent")
	if err == nil {
		t.Error("GetByOwnerName for unknown repo must return an error")
	}
}

// Ownership lives in owner_id, so permission lookups must not stand in for RepoService.IsOwner.
func TestRepoStore_GetPermission_Owner_NoRow(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	s := store.NewRepoStore(db)
	_, err := s.GetPermission(context.Background(), repoID, ownerID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetPermission for the owner: want sql.ErrNoRows, got %v", err)
	}
}

func TestRepoStore_GetPermission_NoRow_Error(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	strangerID := testutil.SeedUser(t, db, "str_"+suffix)

	s := store.NewRepoStore(db)
	_, err := s.GetPermission(context.Background(), repoID, strangerID)
	if err == nil {
		t.Error("GetPermission must return an error when no permission row exists")
	}
}

func TestRepoStore_AddPermission_ThenGet(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	collaboratorID := testutil.SeedUser(t, db, "collab_"+suffix)
	t.Cleanup(func() {
		testutil.Exec(t, db,
			`DELETE FROM permissions WHERE user_id = $1 AND repo_id = $2`, collaboratorID, repoID)
	})

	s := store.NewRepoStore(db)
	if err := s.AddPermission(context.Background(), repoID, collaboratorID, "writer"); err != nil {
		t.Fatalf("AddPermission: %v", err)
	}

	role, err := s.GetPermission(context.Background(), repoID, collaboratorID)
	if err != nil {
		t.Fatalf("GetPermission after add: %v", err)
	}
	if role != "writer" {
		t.Errorf("want role %q, got %q", "writer", role)
	}
}

func TestRepoStore_AddPermission_Upsert(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	collaboratorID := testutil.SeedUser(t, db, "upsert_"+suffix)
	t.Cleanup(func() {
		testutil.Exec(t, db,
			`DELETE FROM permissions WHERE user_id = $1 AND repo_id = $2`, collaboratorID, repoID)
	})

	s := store.NewRepoStore(db)
	_ = s.AddPermission(context.Background(), repoID, collaboratorID, "reader")
	if err := s.AddPermission(context.Background(), repoID, collaboratorID, "admin"); err != nil {
		t.Fatalf("AddPermission upsert: %v", err)
	}

	role, err := s.GetPermission(context.Background(), repoID, collaboratorID)
	if err != nil {
		t.Fatalf("GetPermission after upsert: %v", err)
	}
	if role != "admin" {
		t.Errorf("want role %q after upsert, got %q", "admin", role)
	}
}

func TestRepoStore_CreateWithOwnerName_AssignsID(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix

	s := store.NewRepoStore(db)
	r := &model.Repository{
		OwnerID:       ownerID,
		OwnerName:     ownerName,
		Name:          "newrepo_" + suffix,
		DefaultBranch: "main",
	}
	if err := s.CreateWithOwnerName(context.Background(), r); err != nil {
		t.Fatalf("CreateWithOwnerName: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, r.ID)
	})

	if r.ID == 0 {
		t.Error("CreateWithOwnerName must populate a non-zero ID")
	}
	if r.CreatedAt.IsZero() {
		t.Error("CreateWithOwnerName must populate CreatedAt")
	}
}

// Owners whose names differ only in case share one directory on a
// case-insensitive filesystem, so one's row must hold the name for the other.
func TestRepoStore_NameHeld_IgnoresOwnerCase(t *testing.T) {
	db := openStoreDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)

	held, err := store.NewRepoStore(db).NameHeld(context.Background(), "TestUser_"+suffix, "TestRepo_"+suffix)
	if err != nil {
		t.Fatalf("NameHeld: %v", err)
	}
	if !held {
		t.Error("NameHeld misses a row whose owner name differs only in case")
	}
}
