package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestOrgStore_SearchMembers(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	s := store.NewOrgStore(db)

	org := &model.Organization{Name: "search_" + suffix}
	if err := s.Create(ctx, org); err != nil {
		t.Fatalf("Create: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, db, org.ID)

	owner := testutil.SeedUser(t, db, "Daisy_"+suffix)
	member := testutil.SeedUser(t, db, "rchen_"+suffix)
	percent := testutil.SeedUser(t, db, "pct_"+suffix)
	testutil.Exec(t, db, `UPDATE users SET name = 'Rui Chen' WHERE id = $1`, member)
	testutil.Exec(t, db, `UPDATE users SET name = '100% done' WHERE id = $1`, percent)
	for _, m := range []struct {
		id   int64
		role model.OrgRole
	}{{owner, model.OrgRoleOwner}, {member, model.OrgRoleMember}, {percent, model.OrgRoleMember}} {
		if err := s.AddMember(ctx, org.ID, m.id, m.role); err != nil {
			t.Fatalf("AddMember: %v", err)
		}
	}

	names := func(q string, role model.OrgRole) []int64 {
		t.Helper()
		ms, err := s.SearchMembers(ctx, org.ID, q, role)
		if err != nil {
			t.Fatalf("SearchMembers(%q, %q): %v", q, role, err)
		}
		ids := make([]int64, 0, len(ms))
		for _, m := range ms {
			ids = append(ids, m.UserID)
		}
		return ids
	}
	same := func(got []int64, want ...int64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	cases := []struct {
		name string
		q    string
		role model.OrgRole
		want []int64
	}{
		{"everyone in join order", "", "", []int64{owner, member, percent}},
		{"username, any case", "DAISY", "", []int64{owner}},
		{"display name substring", "chen", "", []int64{member}},
		{"display name, other words", "rui", "", []int64{member}},
		{"role only", "", model.OrgRoleMember, []int64{member, percent}},
		{"text and role", "daisy", model.OrgRoleMember, nil},
		{"percent is literal", "%", "", []int64{percent}},
		{"underscore is literal", "da_sy", "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := names(c.q, c.role); !same(got, c.want...) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
