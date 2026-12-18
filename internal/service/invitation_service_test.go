package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestInvitationService_RefusesAnAddressWithAnAccount(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	inv := newAdminUserServices(t, db).Invitation
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	takenID := testutil.SeedUser(t, db, "taken_"+sfx)
	taken := strings.ToUpper("testuser_taken_" + sfx + "@test.invalid")
	secondary := "secondary_" + sfx + "@test.invalid"
	testutil.Exec(t, db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, takenID, secondary)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })

	if _, err := inv.Create(ctx, adminID, taken); !errors.Is(err, service.ErrEmailTaken) {
		t.Errorf("address with an account: err = %v, want ErrEmailTaken", err)
	}
	if _, err := inv.Create(ctx, adminID, strings.ToUpper(secondary)); !errors.Is(err, service.ErrEmailTaken) {
		t.Errorf("an account's secondary address: err = %v, want ErrEmailTaken", err)
	}
	if _, err := inv.Create(ctx, adminID, "not an address"); !errors.Is(err, service.ErrInvalidEmail) {
		t.Errorf("invalid address: err = %v, want ErrInvalidEmail", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM invitations WHERE invited_by_id = $1`, adminID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("refused invitations stored %d rows (%v)", n, err)
	}

	before, err := inv.CountPending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := inv.Create(ctx, adminID, "  fresh_"+sfx+"@test.invalid ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != "fresh_"+sfx+"@test.invalid" {
		t.Errorf("email stored as %q, want it trimmed", got.Email)
	}
	if after, err := inv.CountPending(ctx); err != nil || after < before+1 {
		t.Errorf("pending count %d -> %d (%v), want it to rise", before, after, err)
	}
}

func TestInvitationService_CreateWithOrg(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	svc := newAdminUserServices(t, db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })
	org, err := svc.Org.Create(ctx, adminID, "invsvc_"+sfx, "", "")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, db, org.ID)
	email := func(tag string) string { return tag + "_" + sfx + "@test.invalid" }

	if _, err := svc.Invitation.CreateWithOrg(ctx, adminID, email("a"), "nope_"+sfx, model.OrgRoleMember); !errors.Is(err, service.ErrInvitationOrgNotFound) {
		t.Errorf("unknown org: err = %v", err)
	}
	if _, err := svc.Invitation.CreateWithOrg(ctx, adminID, email("b"), org.Name, "admin"); !errors.Is(err, service.ErrInvalidOrgRole) {
		t.Errorf("unknown role: err = %v", err)
	}
	inv, err := svc.Invitation.CreateWithOrg(ctx, adminID, email("c"), " "+org.Name+" ", "")
	if err != nil {
		t.Fatalf("org with no role: %v", err)
	}
	if inv.OrgID == nil || *inv.OrgID != org.ID || inv.OrgRole != model.OrgRoleMember || inv.OrgName != org.Name {
		t.Errorf("invitation = %+v; want %s as member", inv, org.Name)
	}
	inv, err = svc.Invitation.CreateWithOrg(ctx, adminID, email("d"), "", model.OrgRoleOwner)
	if err != nil || inv.OrgID != nil || inv.OrgRole != "" {
		t.Errorf("no org: %+v, %v; a role alone names no org", inv, err)
	}
}
