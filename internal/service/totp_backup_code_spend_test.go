package service_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const backupCodeRounds = 30

type backupCodeEnv struct {
	db     *sql.DB
	users  *store.UserStore
	totp   *service.TOTPService
	userID int64
}

func newBackupCodeEnv(t *testing.T) backupCodeEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	users := store.NewUserStore(db)
	return backupCodeEnv{db, users, service.NewTOTPService(users), testutil.SeedUser(t, db, testutil.UniqueSuffix(t))}
}

func (e backupCodeEnv) issue(t *testing.T) (raw, hashes []string) {
	t.Helper()
	raw, hashes, err := e.totp.GenerateBackupCodes()
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if err := e.users.SetBackupCodes(context.Background(), e.userID, hashes); err != nil {
		t.Fatalf("SetBackupCodes: %v", err)
	}
	return raw, hashes
}

func (e backupCodeEnv) stored(t *testing.T) []string {
	t.Helper()
	u, err := e.users.GetByIDWithTOTP(context.Background(), e.userID)
	if err != nil {
		t.Fatalf("GetByIDWithTOTP: %v", err)
	}
	return u.TOTPBackupCodes
}

func (e backupCodeEnv) verify(code string) func() error {
	return func() error { return e.totp.VerifyBackupCode(context.Background(), e.userID, code) }
}

func TestTOTPService_VerifyBackupCode_OneSuccessPerCode(t *testing.T) {
	e := newBackupCodeEnv(t)
	for round := range backupCodeRounds {
		raw, hashes := e.issue(t)
		use := e.verify(raw[0])

		successes := 0
		for _, err := range runTogether(use, use, use, use) {
			if err == nil {
				successes++
			} else if err.Error() != "invalid backup code" {
				t.Errorf("round %d: error = %q, want the invalid code error", round, err)
			}
		}
		if successes != 1 {
			t.Errorf("round %d: %d successes, want 1", round, successes)
		}
		if got := e.stored(t); !slices.Equal(got, hashes[1:]) {
			t.Errorf("round %d: %d codes left, want the 9 others", round, len(got))
		}
	}
}

func TestTOTPService_VerifyBackupCode_RemovesEachCode(t *testing.T) {
	e := newBackupCodeEnv(t)
	for round := range backupCodeRounds {
		raw, hashes := e.issue(t)

		for i, err := range runTogether(e.verify(raw[0]), e.verify(raw[1])) {
			if err != nil {
				t.Errorf("round %d: code %d: %v", round, i, err)
			}
		}
		if got := e.stored(t); !slices.Equal(got, hashes[2:]) {
			t.Errorf("round %d: %d codes left, want the 8 others", round, len(got))
		}
	}
}

func TestTOTPService_VerifyBackupCode_KeepsNewCodes(t *testing.T) {
	e := newBackupCodeEnv(t)
	_, newHashes, err := e.totp.GenerateBackupCodes()
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	for round := range backupCodeRounds {
		raw, _ := e.issue(t)

		errs := runTogether(e.verify(raw[9]), func() error {
			return e.users.SetBackupCodes(context.Background(), e.userID, newHashes)
		})
		if errs[1] != nil {
			t.Fatalf("round %d: SetBackupCodes: %v", round, errs[1])
		}
		if got := e.stored(t); !slices.Equal(got, newHashes) {
			t.Errorf("round %d: stored codes are not the new ones", round)
		}
	}
}

func TestTOTPService_VerifyBackupCode_TurnedOffLeavesNoCodes(t *testing.T) {
	e := newBackupCodeEnv(t)
	for round := range backupCodeRounds {
		testutil.Exec(t, e.db, `UPDATE users SET totp_enabled = TRUE, totp_secret = 'S' WHERE id = $1`, e.userID)
		raw, _ := e.issue(t)

		errs := runTogether(e.verify(raw[9]), func() error { return e.totp.TurnOff(context.Background(), e.userID) })
		if errs[1] != nil {
			t.Fatalf("round %d: TurnOff: %v", round, errs[1])
		}
		if got := e.stored(t); len(got) != 0 {
			t.Errorf("round %d: %d codes left, want none", round, len(got))
		}
	}
}
