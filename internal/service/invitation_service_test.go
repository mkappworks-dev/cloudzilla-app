package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestInvitationService_RefusesAnAddressWithAnAccount(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	inv := newAdminUserServices(t, db).Invitation
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SeedUser(t, db, "taken_"+sfx)
	taken := strings.ToUpper("testuser_taken_" + sfx + "@test.invalid")
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })

	if _, err := inv.Create(ctx, adminID, taken); !errors.Is(err, service.ErrEmailTaken) {
		t.Errorf("address with an account: err = %v, want ErrEmailTaken", err)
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
