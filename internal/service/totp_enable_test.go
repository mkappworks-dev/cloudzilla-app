package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestTOTPService_Enable_SavesBackupCodesInTheSameStep(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	totp := service.NewTOTPService(users)
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)

	fn := "refuse_codes_" + suffix
	testutil.Exec(t, db, `CREATE FUNCTION `+fn+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'codes refused'; END $$`)
	t.Cleanup(func() { testutil.Exec(t, db, `DROP FUNCTION `+fn+` CASCADE`) })
	testutil.Exec(t, db, fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON users FOR EACH ROW
		WHEN (NEW.id = %d AND NEW.totp_backup_codes IS NOT NULL) EXECUTE FUNCTION %s()`, fn, userID, fn))

	if codes, err := totp.Enable(ctx, userID, testutil.TestTOTPSecret, testutil.TOTPCode(t, testutil.TestTOTPSecret)); err == nil || codes != nil {
		t.Fatalf("Enable = %d codes, %v; want an error", len(codes), err)
	}
	u, err := users.GetByIDWithTOTP(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if u.TOTPEnabled || u.TOTPSecret.Valid || u.TOTPLastStep != 0 || len(u.TOTPBackupCodes) != 0 {
		t.Errorf("after a failed Enable: enabled = %v, secret stored = %v, step = %d, %d codes; want none of them",
			u.TOTPEnabled, u.TOTPSecret.Valid, u.TOTPLastStep, len(u.TOTPBackupCodes))
	}

	testutil.Exec(t, db, `DROP TRIGGER `+fn+` ON users`)
	codes, err := totp.Enable(ctx, userID, testutil.TestTOTPSecret, testutil.TOTPCode(t, testutil.TestTOTPSecret))
	if err != nil || len(codes) != 10 {
		t.Fatalf("Enable = %d codes, %v; want 10", len(codes), err)
	}
	if err := totp.VerifyBackupCode(ctx, userID, codes[9]); err != nil {
		t.Errorf("a returned code is not stored: %v", err)
	}
}
