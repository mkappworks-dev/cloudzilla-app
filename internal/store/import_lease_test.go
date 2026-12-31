package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestImportStore_RenewFailsOnceAnotherServerHoldsTheLease(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	id := "import" + suffix
	testutil.Exec(t, db, `INSERT INTO imports (id, user_id, source_url, owner_id, owner_name, name, lease_holder, lease_until)
		VALUES ($1, $2, 'https://example.test/x.git', $2, $3, 'x', 'first', NOW() + INTERVAL '1 minute')`, id, userID, "testuser_"+suffix)
	s, ctx := store.NewImportStore(db), context.Background()
	if stop, err := s.Renew(ctx, id, "first", "", time.Minute); stop || err != nil {
		t.Fatalf("the holder: %v, %v", stop, err)
	}

	testutil.Exec(t, db, `UPDATE imports SET lease_until = NOW() - INTERVAL '1 second' WHERE id = $1`, id)
	if taken, err := s.ClaimAbandoned(ctx, "second", time.Minute, 1); err != nil || len(taken) != 1 {
		t.Fatalf("claimed %d, %v", len(taken), err)
	}
	if _, err := s.Renew(ctx, id, "first", "", time.Minute); !errors.Is(err, store.ErrImportLeaseLost) {
		t.Errorf("the first server: %v, want ErrImportLeaseLost", err)
	}
	if _, err := s.Renew(ctx, id, "second", "", time.Minute); err != nil {
		t.Errorf("the second server: %v", err)
	}
}
