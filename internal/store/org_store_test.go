package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestOrgStore_Create_AssignsID(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	os := store.NewOrgStore(db)

	org := &model.Organization{
		Name:        "testorg_" + suffix,
		DisplayName: "Test Org",
	}
	if err := os.Create(context.Background(), org); err != nil {
		t.Fatalf("Create: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, db, org.ID)
	if org.ID == 0 {
		t.Error("Create must assign a non-zero ID")
	}
}

func TestOrgStore_GetByName_ReturnsOrg(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	os := store.NewOrgStore(db)

	org := &model.Organization{Name: "findable_" + suffix, DisplayName: "Findable"}
	if err := os.Create(context.Background(), org); err != nil {
		t.Fatalf("Create: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, db, org.ID)

	found, err := os.GetByName(context.Background(), "findable_"+suffix)
	if err != nil {
		t.Fatalf("GetByName: %v", err)
	}
	if found.ID != org.ID {
		t.Errorf("want org ID %d, got %d", org.ID, found.ID)
	}
}

func TestOrgStore_GetByName_Unknown_Error(t *testing.T) {
	db := testutil.OpenTestDB(t)
	os := store.NewOrgStore(db)

	_, err := os.GetByName(context.Background(), "does_not_exist_org")
	if err == nil {
		t.Error("GetByName must return an error for an unknown org name")
	}
}

func TestOrgStore_ListMembers_ReturnsAllMembers(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	os := store.NewOrgStore(db)
	m1 := testutil.SeedUser(t, db, "lm1_"+suffix)
	m2 := testutil.SeedUser(t, db, "lm2_"+suffix)

	org := &model.Organization{Name: "org_list_" + suffix, DisplayName: "Org"}
	if err := os.Create(context.Background(), org); err != nil {
		t.Fatalf("Create org: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, db, org.ID)
	for _, uid := range []int64{m1, m2} {
		if err := os.AddMember(context.Background(), org.ID, uid, model.OrgRoleMember); err != nil {
			t.Fatalf("AddMember: %v", err)
		}
	}

	members, err := os.ListMembers(context.Background(), org.ID)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) < 2 {
		t.Errorf("want at least 2 members, got %d", len(members))
	}
}
