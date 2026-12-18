package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestInvitationStore_SecondaryAddressIsTaken(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	s := store.NewInvitationStore(db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	userID := testutil.SeedUser(t, db, "sec_"+sfx)
	secondary := "secondary_" + sfx + "@test.invalid"
	testutil.Exec(t, db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, userID, secondary)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })

	inv := &model.Invitation{Token: "t_" + sfx, Email: strings.ToUpper(secondary), InvitedByID: adminID,
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now()}
	if err := s.Create(ctx, inv); !errors.Is(err, store.ErrEmailTaken) {
		t.Errorf("Create for a secondary address: err = %v, want ErrEmailTaken", err)
	}

	// An invitation that predates the secondary address is dead too.
	late := "late_" + sfx + "@test.invalid"
	_, token := testutil.SeedInvitation(t, db, late, time.Now().Add(time.Hour))
	if _, err := s.GetUsableByToken(ctx, token); err != nil {
		t.Fatalf("before the claim: %v", err)
	}
	testutil.Exec(t, db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, userID, strings.ToUpper(late))
	if _, err := s.GetUsableByToken(ctx, token); !errors.Is(err, store.ErrInvitationUnusable) {
		t.Errorf("after the claim: err = %v, want ErrInvitationUnusable", err)
	}
}
