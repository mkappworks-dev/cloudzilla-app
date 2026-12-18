package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestInvitationStore_OrgRole(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	invs := store.NewInvitationStore(db)
	users := store.NewUserStore(db)
	orgs := store.NewOrgStore(db)

	newOrg := func(t *testing.T) *model.Organization {
		t.Helper()
		o := &model.Organization{Name: "invorg_" + testutil.UniqueSuffix(t)}
		if err := orgs.Create(ctx, o); err != nil {
			t.Fatalf("create org: %v", err)
		}
		testutil.DeleteOrgOnCleanup(t, db, o.ID)
		return o
	}
	invite := func(t *testing.T, org *model.Organization, role model.OrgRole) *model.Invitation {
		t.Helper()
		sfx := testutil.UniqueSuffix(t)
		inv := &model.Invitation{
			Token: "orginv_" + sfx, Email: "orginv_" + sfx + "@test.invalid",
			InvitedByID: testutil.SeedSuperadmin(t, db, sfx), ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
		}
		if org != nil {
			inv.OrgID, inv.OrgRole = &org.ID, role
		}
		if err := invs.Create(ctx, inv); err != nil {
			t.Fatalf("create invitation: %v", err)
		}
		t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE id = $1`, inv.ID) })
		return inv
	}
	redeem := func(t *testing.T, inv *model.Invitation) *model.User {
		t.Helper()
		u := &model.User{Username: "orginv_" + testutil.UniqueSuffix(t), Email: inv.Email, PasswordHash: "x", IsInvited: true}
		if err := users.CreateFromInvitation(ctx, u, inv.ID); err != nil {
			t.Fatalf("CreateFromInvitation: %v", err)
		}
		t.Cleanup(func() { testutil.DeleteUsers(t, db, u.ID) })
		return u
	}

	t.Run("reads the org back and joins it on redemption", func(t *testing.T) {
		org := newOrg(t)
		inv := invite(t, org, model.OrgRoleOwner)
		got, err := invs.GetUsableByToken(ctx, inv.Token)
		if err != nil {
			t.Fatalf("GetUsableByToken: %v", err)
		}
		if got.OrgID == nil || *got.OrgID != org.ID || got.OrgRole != model.OrgRoleOwner || got.OrgName != org.Name {
			t.Errorf("invitation = %+v", got)
		}
		list, err := invs.ListAll(ctx)
		if err != nil {
			t.Fatalf("ListAll: %v", err)
		}
		found := false
		for _, l := range list {
			if l.ID == inv.ID {
				found = l.OrgName == org.Name && l.OrgRole == model.OrgRoleOwner
			}
		}
		if !found {
			t.Error("ListAll lacks the invitation's org")
		}

		u := redeem(t, inv)
		m, err := orgs.GetMember(ctx, org.ID, u.ID)
		if err != nil || m.Role != model.OrgRoleOwner {
			t.Errorf("membership = %+v, %v; want owner", m, err)
		}
	})

	t.Run("an org deleted before redemption leaves the account alone", func(t *testing.T) {
		org := newOrg(t)
		inv := invite(t, org, model.OrgRoleMember)
		testutil.Exec(t, db, `DELETE FROM organizations WHERE id = $1`, org.ID)
		got, err := invs.GetUsableByToken(ctx, inv.Token)
		if err != nil || got.OrgID != nil || got.OrgName != "" {
			t.Fatalf("after delete: %+v, %v", got, err)
		}
		u := redeem(t, inv)
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM org_members WHERE user_id = $1`, u.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("memberships = %d, %v", n, err)
		}
	})

	t.Run("no org, no membership", func(t *testing.T) {
		u := redeem(t, invite(t, nil, ""))
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM org_members WHERE user_id = $1`, u.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("memberships = %d, %v", n, err)
		}
	})

	t.Run("an org without a role is refused", func(t *testing.T) {
		org := newOrg(t)
		if _, err := db.Exec(`INSERT INTO invitations (token, email, invited_by_id, expires_at, org_id) VALUES ('x_'||$1, $1, $2, NOW(), $3)`,
			"bad_"+testutil.UniqueSuffix(t)+"@test.invalid", testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t)), org.ID); err == nil {
			t.Error("CHECK admitted org_id without org_role")
		}
	})
}
