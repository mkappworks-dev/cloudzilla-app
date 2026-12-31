package service_test

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const codeStepRounds = 30

type codeStepEnv struct {
	db     *sql.DB
	svc    *service.Services
	userID int64
	clock  *atomic.Int64
}

func newCodeStepEnv(t *testing.T, smtp config.SMTPConfig) codeStepEnv {
	t.Helper()
	svc, db := newVerificationServices(t, smtp)
	userID, _ := testutil.SeedUserWithPassword(t, db, testutil.UniqueSuffix(t), testPassword)
	testutil.EnableTOTP(t, db, userID)
	clock := &atomic.Int64{}
	clock.Store(time.Now().Unix())
	svc.TOTP.WithClock(func() time.Time { return time.Unix(clock.Load(), 0) })
	return codeStepEnv{db, svc, userID, clock}
}

func (e codeStepEnv) tick(steps int64) {
	e.clock.Add(steps * int64(testutil.TOTPPeriod/time.Second))
}

func (e codeStepEnv) code(t *testing.T, offset int) string {
	t.Helper()
	return testutil.TOTPCodeAt(t, testutil.TestTOTPSecret, time.Unix(e.clock.Load(), 0).Add(time.Duration(offset)*testutil.TOTPPeriod))
}

func (e codeStepEnv) signIn(code string) error {
	return e.svc.Reauth.CheckSecondFactor(context.Background(), e.userID, code, "")
}

func (e codeStepEnv) confirm(password, code string) error {
	_, err := e.svc.Reauth.Confirm(context.Background(), e.userID, service.Confirmation{Password: password, Code: code})
	return err
}

func (e codeStepEnv) failures(t *testing.T) (n int) {
	t.Helper()
	if err := e.db.QueryRow(`SELECT reauth_failures FROM users WHERE id = $1`, e.userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e codeStepEnv) lastStep(t *testing.T) (step sql.NullInt64) {
	t.Helper()
	if err := e.db.QueryRow(`SELECT totp_last_step FROM users WHERE id = $1`, e.userID).Scan(&step); err != nil {
		t.Fatal(err)
	}
	return step
}

func wantCode(t *testing.T, what string, err error, accepted bool) {
	t.Helper()
	if accepted && err != nil {
		t.Errorf("%s: err = %v, want it accepted", what, err)
	}
	if !accepted && !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("%s: err = %v, want ErrReauthFailed", what, err)
	}
}

func TestCodeStep_OnlyLaterStepsAreAccepted(t *testing.T) {
	for name, use := range map[string]func(codeStepEnv, string) error{
		"sign-in": codeStepEnv.signIn,
		"confirm": func(e codeStepEnv, code string) error { return e.confirm(testPassword, code) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newCodeStepEnv(t, config.SMTPConfig{})
			if e.lastStep(t).Valid {
				t.Fatal("the account starts with a stored step")
			}
			first := e.code(t, 0)
			wantCode(t, "first code", use(e, first), true)
			wantCode(t, "same code", use(e, first), false)
			wantCode(t, "same code with spaces", use(e, " "+first+" "), false)
			wantCode(t, "previous step", use(e, e.code(t, -1)), false)
			wantCode(t, "next step", use(e, e.code(t, 1)), true)
			e.tick(1)
			wantCode(t, "the accepted step once it is current", use(e, e.code(t, 0)), false)
			e.tick(1)
			wantCode(t, "the step after that", use(e, e.code(t, 0)), true)
		})
	}
}

func TestCodeStep_SharedByEveryUse(t *testing.T) {
	e := newCodeStepEnv(t, config.SMTPConfig{})
	code := e.code(t, 0)
	wantCode(t, "sign-in", e.signIn(code), true)
	wantCode(t, "confirm with the sign-in code", e.confirm(testPassword, code), false)
	wantCode(t, "confirm with the next code", e.confirm(testPassword, e.code(t, 1)), true)
}

func TestCodeStep_StoredStepStaysInTheWindow(t *testing.T) {
	e := newCodeStepEnv(t, config.SMTPConfig{})
	now := e.clock.Load() / 30
	wantCode(t, "next step", e.signIn(e.code(t, 1)), true)
	if got := e.lastStep(t); got.Int64 != now+1 {
		t.Errorf("stored step = %+v, want %d", got, now+1)
	}
	wantCode(t, "two steps ahead", e.signIn(e.code(t, 2)), false)

	e.tick(-2)
	for offset := -1; offset <= 1; offset++ {
		wantCode(t, "a step below the stored one after the clock moved back", e.signIn(e.code(t, offset)), false)
	}
	if got := e.lastStep(t); got.Int64 != now+1 {
		t.Errorf("stored step moved to %+v, want %d", got, now+1)
	}
	e.tick(3)
	wantCode(t, "a later step once the clock caught up", e.signIn(e.code(t, 1)), true)
}

func TestCodeStep_OneSuccessPerCode(t *testing.T) {
	for name, uses := range map[string]func(codeStepEnv, string) []func() error{
		"sign-in": func(e codeStepEnv, code string) []func() error {
			use := func() error { return e.signIn(code) }
			return []func() error{use, use, use, use}
		},
		"sign-in and confirm": func(e codeStepEnv, code string) []func() error {
			use, confirm := func() error { return e.signIn(code) }, func() error { return e.confirm(testPassword, code) }
			return []func() error{use, confirm, use, confirm}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCodeStepEnv(t, config.SMTPConfig{})
			for round := range codeStepRounds {
				testutil.Exec(t, e.db, `UPDATE users SET reauth_failures = 0 WHERE id = $1`, e.userID)
				successes := 0
				for _, err := range runTogether(uses(e, e.code(t, 0))...) {
					if err == nil {
						successes++
					} else if !errors.Is(err, service.ErrReauthFailed) {
						t.Errorf("round %d: err = %v, want ErrReauthFailed", round, err)
					}
				}
				if successes != 1 {
					t.Errorf("round %d: %d successes, want 1", round, successes)
				}
				e.tick(1)
			}
		})
	}
}

func TestCodeStep_AWrongPasswordLeavesTheCodeUsable(t *testing.T) {
	e := newCodeStepEnv(t, config.SMTPConfig{})
	code := e.code(t, 0)
	wantCode(t, "wrong password", e.confirm("not-the-password", code), false)
	if e.lastStep(t).Valid {
		t.Error("a refused confirmation stored a step")
	}
	if n := e.failures(t); n != 1 {
		t.Errorf("reauth_failures = %d, want 1", n)
	}
	wantCode(t, "right password", e.confirm(testPassword, code), true)
}

func TestCodeStep_RepeatingAnAcceptedCodeIsNoFailedAttempt(t *testing.T) {
	for _, password := range []string{testPassword, "not-the-password"} {
		e := newCodeStepEnv(t, config.SMTPConfig{})
		code := e.code(t, 0)
		wantCode(t, "sign-in", e.signIn(code), true)
		for range 6 {
			for what, err := range map[string]error{"confirm": e.confirm(password, code), "sign-in": e.signIn(code)} {
				if !errors.Is(err, service.ErrCodeUsed) {
					t.Errorf("password %q, accepted code again at %s: err = %v, want ErrCodeUsed", password, what, err)
				}
			}
		}
		if n := e.failures(t); n != 0 {
			t.Errorf("password %q: reauth_failures = %d, want 0", password, n)
		}
		if err := e.confirm(password, "000000"); errors.Is(err, service.ErrCodeUsed) {
			t.Errorf("password %q, wrong code: err = %v, want a plain refusal", password, err)
		}
		wantCode(t, "next code", e.confirm(testPassword, e.code(t, 1)), true)
	}
}

func TestCodeStep_AnAcceptedCodeLeavesTheBackupCodeAlone(t *testing.T) {
	e := newCodeStepEnv(t, config.SMTPConfig{})
	raw, hashes, err := e.svc.TOTP.GenerateBackupCodes()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE users SET totp_backup_codes = $2 WHERE id = $1`, e.userID, hashes)
	code := e.code(t, 0)
	wantCode(t, "sign-in", e.signIn(code), true)
	both := e.svc.Reauth.CheckSecondFactor(context.Background(), e.userID, code, raw[0])
	wantCode(t, "accepted code beside a backup code", both, false)
	wantCode(t, "the backup code alone", e.svc.Reauth.CheckSecondFactor(context.Background(), e.userID, "", raw[0]), true)
}

func TestCodeStep_EnablingStartsFromTheEnrolmentCode(t *testing.T) {
	ctx := context.Background()
	e := newCodeStepEnv(t, config.SMTPConfig{})
	wantCode(t, "a later step", e.signIn(e.code(t, 1)), true)
	if err := e.svc.TOTP.TurnOff(ctx, e.userID); err != nil {
		t.Fatal(err)
	}
	if got := e.lastStep(t); got.Valid {
		t.Errorf("stored step after turning 2FA off = %d, want none", got.Int64)
	}

	if _, err := e.svc.TOTP.Enable(ctx, e.userID, testutil.TestTOTPSecret, e.code(t, 0)); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	wantCode(t, "enrolment code", e.signIn(e.code(t, 0)), false)
	wantCode(t, "next code", e.signIn(e.code(t, 1)), true)
}

func TestCodeStep_PasswordReset(t *testing.T) {
	ctx := context.Background()
	smtp, box := testutil.FakeSMTP(t)
	e := newCodeStepEnv(t, smtp)
	u, err := e.svc.User.GetByID(ctx, e.userID)
	if err != nil {
		t.Fatal(err)
	}
	token := requestReset(t, e.svc, box, u.Email)
	code := e.code(t, 0)
	wantCode(t, "sign-in", e.signIn(code), true)

	_, _, err = e.svc.PasswordReset.Reset(ctx, token, newPassword, code)
	wantCode(t, "reset with the sign-in code", err, false)
	if passwordIs(t, e.db, e.userID, newPassword) {
		t.Fatal("a refused reset changed the password")
	}
	next := e.code(t, 1)
	_, _, err = e.svc.PasswordReset.Reset(ctx, token, newPassword, next)
	wantCode(t, "reset with the next code", err, true)
	wantCode(t, "sign-in with the reset code", e.signIn(next), false)
}
