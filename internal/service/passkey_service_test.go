package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const passkeyBase = "https://git.example.com"

type passkeyFixture struct {
	db     *sql.DB
	svc    *PasskeyService
	device *testutil.Authenticator
	userID int64
}

func passkeyServiceAt(db *sql.DB, base string) *PasskeyService {
	return NewPasskeyService(store.NewPasskeyStore(db), store.NewUserStore(db), NewAuditService(store.NewAuditLogStore(db)), base)
}

func newPasskeyFixture(t *testing.T) *passkeyFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	return &passkeyFixture{db: db, svc: passkeyServiceAt(db, passkeyBase), device: testutil.NewAuthenticator(passkeyBase),
		userID: testutil.SeedUser(t, db, testutil.UniqueSuffix(t))}
}

func encoded(t *testing.T, v any, err error) []byte {
	t.Helper()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *passkeyFixture) tryAdd(t *testing.T) (*model.Passkey, error) {
	t.Helper()
	options, err := f.svc.BeginAdd(t.Context(), f.userID)
	return f.svc.FinishAdd(t.Context(), f.userID, "Laptop", f.device.Create(t, encoded(t, options, err)))
}

func (f *passkeyFixture) add(t *testing.T) *model.Passkey {
	t.Helper()
	p, err := f.tryAdd(t)
	if err != nil {
		t.Fatalf("add passkey: %v", err)
	}
	return p
}

func (f *passkeyFixture) checkOptions(t *testing.T, purpose model.PasskeyPurpose) []byte {
	t.Helper()
	options, err := f.svc.BeginCheck(t.Context(), purpose, f.userID)
	return encoded(t, options, err)
}

func (f *passkeyFixture) check(t *testing.T) error {
	t.Helper()
	return f.svc.Check(t.Context(), model.PasskeyConfirm, f.userID, string(f.device.Get(t, f.checkOptions(t, model.PasskeyConfirm))))
}

func (f *passkeyFixture) signIn(t *testing.T) (*model.Passkey, error) {
	t.Helper()
	options, nonce, err := f.svc.BeginSignIn(t.Context())
	return f.svc.FinishSignIn(t.Context(), nonce, f.device.Get(t, encoded(t, options, err)))
}

func TestPasskeys_AddThenSignInAndCheck(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	added := f.add(t)
	if !added.BackupState || added.RPID != "git.example.com" || len(added.Transports) != 1 || added.Transports[0] != "internal" {
		t.Errorf("stored passkey = %+v", added)
	}
	for range 2 {
		p, err := f.signIn(t)
		if err != nil || p.UserID != f.userID {
			t.Fatalf("sign in = %+v, %v", p, err)
		}
		if err := f.check(t); err != nil {
			t.Fatalf("check: %v", err)
		}
	}
	keys, err := f.svc.List(t.Context(), f.userID)
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil {
		t.Errorf("list = %+v, %v", keys, err)
	}
}

func TestPasskeys_RefuseLies(t *testing.T) {
	zero := uint32(0)
	for name, lie := range map[string]func(*testutil.Authenticator){
		"origin":            func(a *testutil.Authenticator) { a.LieOrigin = "https://git.example.com.evil.test" },
		"port":              func(a *testutil.Authenticator) { a.LieOrigin = passkeyBase + ":8443" },
		"hostname":          func(a *testutil.Authenticator) { a.LieRPID = "example.com" },
		"challenge":         func(a *testutil.Authenticator) { a.LieChallenge = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" },
		"user handle":       func(a *testutil.Authenticator) { a.LieHandle = []byte("someone-else") },
		"signature":         func(a *testutil.Authenticator) { a.SignWithAnotherKey = true },
		"counter":           func(a *testutil.Authenticator) { a.LieCounter = &zero },
		"user verification": func(a *testutil.Authenticator) { a.SkipUserVerified = true },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPasskeyFixture(t)
			f.device.Counts = true
			f.add(t)
			if err := f.check(t); err != nil {
				t.Fatalf("honest check: %v", err)
			}
			honest := *f.device
			lie(f.device)
			if err := f.check(t); !errors.Is(err, ErrPasskeyFailed) {
				t.Errorf("check = %v", err)
			}
			if _, err := f.signIn(t); !errors.Is(err, ErrPasskeyFailed) {
				t.Errorf("sign in = %v", err)
			}
			*f.device = honest
			if err := f.check(t); err != nil {
				t.Errorf("honest check afterwards: %v", err)
			}
		})
	}
}

func TestPasskeys_CounterThatStandsStillIsAudited(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Counts = true
	f.add(t)
	five := uint32(5)
	f.device.LieCounter = &five
	if err := f.check(t); err != nil {
		t.Fatalf("first use at 5: %v", err)
	}
	if err := f.check(t); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("second use at 5 = %v", err)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`, model.AuditActionPasskeyCloneSuspected, f.userID).Scan(&n); err != nil || n != 1 {
		t.Errorf("clone audit entries = %d, %v", n, err)
	}
}

func TestPasskeys_ChallengeServesItsPurposeOnly(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	f.add(t)
	purposes := []model.PasskeyPurpose{model.PasskeySecondFactor, model.PasskeyConfirm, model.PasskeyPasswordReset}
	for _, made := range purposes {
		for _, used := range purposes {
			answer := string(f.device.Get(t, f.checkOptions(t, made)))
			err := f.svc.Check(t.Context(), used, f.userID, answer)
			if (made == used) != (err == nil) {
				t.Errorf("challenge for %s used for %s: %v", made, used, err)
			}
			if err := f.svc.Check(t.Context(), made, f.userID, answer); !errors.Is(err, ErrPasskeyFailed) {
				t.Errorf("challenge for %s answered again: %v", made, err)
			}
		}
		options, nonce, err := f.svc.BeginSignIn(t.Context())
		if err := f.svc.Check(t.Context(), made, f.userID, string(f.device.Get(t, encoded(t, options, err)))); !errors.Is(err, ErrPasskeyFailed) {
			t.Errorf("sign-in challenge used for %s: %v", made, err)
		}
		if _, err := f.svc.FinishSignIn(t.Context(), nonce, f.device.Get(t, f.checkOptions(t, made))); !errors.Is(err, ErrPasskeyFailed) {
			t.Errorf("challenge for %s used to sign in: %v", made, err)
		}
	}
	options, err := f.svc.BeginAdd(t.Context(), f.userID)
	other := testutil.NewAuthenticator(passkeyBase)
	creation := other.Create(t, encoded(t, options, err))
	if _, err := f.svc.FinishSignIn(t.Context(), "", creation); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("a new passkey's answer signed in: %v", err)
	}
}

func TestPasskeys_ChallengeIsBoundToUserAndBrowser(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	f.add(t)
	mallory := *f
	mallory.userID, mallory.device = testutil.SeedUser(t, f.db, testutil.UniqueSuffix(t)), testutil.NewAuthenticator(passkeyBase)
	mallory.device.Synced = true
	mallory.add(t)

	if err := f.svc.Check(t.Context(), model.PasskeyConfirm, f.userID, string(mallory.device.Get(t, mallory.checkOptions(t, model.PasskeyConfirm)))); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("another user's challenge and passkey: %v", err)
	}
	mallory.device.IgnoreAllowedOnes = true
	if err := f.svc.Check(t.Context(), model.PasskeyConfirm, f.userID, string(mallory.device.Get(t, f.checkOptions(t, model.PasskeyConfirm)))); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("another user's passkey: %v", err)
	}
	options, _, err := f.svc.BeginSignIn(t.Context())
	if _, err := f.svc.FinishSignIn(t.Context(), "another browser", f.device.Get(t, encoded(t, options, err))); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("another browser's challenge: %v", err)
	}
	creation, err := mallory.svc.BeginAdd(t.Context(), mallory.userID)
	if _, err := f.svc.FinishAdd(t.Context(), f.userID, "x", testutil.NewAuthenticator(passkeyBase).Create(t, encoded(t, creation, err))); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("another user's creation challenge: %v", err)
	}
}

func TestPasskeys_ExpiredChallengeIsRefused(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	f.add(t)
	answer := string(f.device.Get(t, f.checkOptions(t, model.PasskeyConfirm)))
	testutil.Exec(t, f.db, `UPDATE passkey_challenges SET expires_at = NOW() - INTERVAL '1 second' WHERE user_id = $1`, f.userID)
	if err := f.svc.Check(t.Context(), model.PasskeyConfirm, f.userID, answer); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("expired challenge = %v", err)
	}
}

func atOnce(n int, do func() error) (succeeded int) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	for range n {
		wg.Go(func() {
			if do() == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return succeeded
}

func TestPasskeys_OneAnswerCountsOnceAtTheSameMoment(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	options, err := f.svc.BeginAdd(t.Context(), f.userID)
	creation := f.device.Create(t, encoded(t, options, err))
	if n := atOnce(8, func() error {
		_, err := f.svc.FinishAdd(context.Background(), f.userID, "Laptop", creation)
		return err
	}); n != 1 {
		t.Errorf("one creation succeeded %d times", n)
	}
	answer := string(f.device.Get(t, f.checkOptions(t, model.PasskeyConfirm)))
	if n := atOnce(8, func() error { return f.svc.Check(context.Background(), model.PasskeyConfirm, f.userID, answer) }); n != 1 {
		t.Errorf("one answer succeeded %d times", n)
	}
}

func TestPasskeys_FollowTheHostname(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.Synced = true
	f.add(t)
	here := f.svc

	f.svc = passkeyServiceAt(f.db, "https://new.example.com")
	if ok, err := f.svc.HasUsable(t.Context(), f.userID); ok || err != nil {
		t.Errorf("usable at another hostname = %v, %v", ok, err)
	}
	if _, err := f.svc.BeginCheck(t.Context(), model.PasskeyConfirm, f.userID); !errors.Is(err, ErrNoPasskeys) {
		t.Errorf("begin at another hostname = %v", err)
	}
	f.device.IgnoreAllowedOnes, f.device.Origin = true, "https://new.example.com"
	if _, err := f.signIn(t); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("sign in at another hostname = %v", err)
	}
	f.device.LieRPID = "new.example.com"
	if _, err := f.signIn(t); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("sign in claiming the other hostname = %v", err)
	}

	f.device.Origin, f.device.LieRPID = passkeyBase+":8443", ""
	f.svc = passkeyServiceAt(f.db, passkeyBase+":8443")
	if _, err := f.signIn(t); err != nil {
		t.Errorf("sign in after only the port changed: %v", err)
	}
	f.svc, f.device.Origin = here, passkeyBase
	if _, err := f.signIn(t); err != nil {
		t.Errorf("sign in with the hostname back: %v", err)
	}
}

func TestPasskeys_OffRefusesEveryCeremony(t *testing.T) {
	f := newPasskeyFixture(t)
	p := f.add(t)
	off := passkeyServiceAt(f.db, "http://192.0.2.1:8080")
	_, addErr := off.BeginAdd(t.Context(), f.userID)
	_, _, signInErr := off.BeginSignIn(t.Context())
	_, checkErr := off.BeginCheck(t.Context(), model.PasskeyConfirm, f.userID)
	_, finishAddErr := off.FinishAdd(t.Context(), f.userID, "x", nil)
	_, finishErr := off.FinishSignIn(t.Context(), "", nil)
	for _, err := range []error{addErr, signInErr, checkErr, finishAddErr, finishErr, off.Check(t.Context(), model.PasskeyConfirm, f.userID, "")} {
		if !errors.Is(err, ErrPasskeysOff) {
			t.Errorf("while off: %v", err)
		}
	}
	if _, err := off.Remove(t.Context(), f.userID, p.ID); err != nil {
		t.Errorf("remove while off: %v", err)
	}
}

func TestPasskeys_RefuseOlderSecurityKeys(t *testing.T) {
	f := newPasskeyFixture(t)
	f.device.NotDiscoverable = true
	if _, err := f.tryAdd(t); !errors.Is(err, ErrPasskeyUnsupported) {
		t.Errorf("not discoverable = %v", err)
	}
	f.device.NotDiscoverable, f.device.SkipUserVerified = false, true
	if _, err := f.tryAdd(t); !errors.Is(err, ErrPasskeyUnsupported) {
		t.Errorf("no user verification = %v", err)
	}
	f.device.SkipUserVerified, f.device.LieOrigin = false, "https://evil.test"
	if _, err := f.tryAdd(t); !errors.Is(err, ErrPasskeyFailed) {
		t.Errorf("wrong origin = %v", err)
	}
	f.device.LieOrigin, f.device.UnaskedExtensionKey = "", "appid"
	if _, err := f.tryAdd(t); err != nil {
		t.Errorf("an extension nobody asked for: %v", err)
	}
	if keys, _ := f.svc.List(t.Context(), f.userID); len(keys) != 1 {
		t.Errorf("stored %d passkeys, want 1", len(keys))
	}
}

func TestPasskeys_LimitHoldsAtBothSteps(t *testing.T) {
	f := newPasskeyFixture(t)
	var options, last []byte
	for range model.MaxPasskeysPerUser - 1 {
		f.device = testutil.NewAuthenticator(passkeyBase)
		f.add(t)
	}
	o, err := f.svc.BeginAdd(t.Context(), f.userID)
	options = encoded(t, o, err)
	o, err = f.svc.BeginAdd(t.Context(), f.userID)
	last = encoded(t, o, err)
	if _, err := f.svc.FinishAdd(t.Context(), f.userID, "20th", testutil.NewAuthenticator(passkeyBase).Create(t, options)); err != nil {
		t.Fatalf("20th: %v", err)
	}
	if _, err := f.svc.FinishAdd(t.Context(), f.userID, "21st", testutil.NewAuthenticator(passkeyBase).Create(t, last)); !errors.Is(err, ErrPasskeyLimit) {
		t.Errorf("21st already under way = %v", err)
	}
	if _, err := f.svc.BeginAdd(t.Context(), f.userID); !errors.Is(err, ErrPasskeyLimit) {
		t.Errorf("begin the 21st = %v", err)
	}
}

func TestPasskeys_RenameAndRemoveAreTheOwners(t *testing.T) {
	f := newPasskeyFixture(t)
	p := f.add(t)
	stranger := testutil.SeedUser(t, f.db, testutil.UniqueSuffix(t))
	if err := f.svc.Rename(t.Context(), stranger, p.ID, "mine"); !errors.Is(err, ErrPasskeyNotFound) {
		t.Errorf("stranger's rename = %v", err)
	}
	if _, err := f.svc.Remove(t.Context(), stranger, p.ID); !errors.Is(err, ErrPasskeyNotFound) {
		t.Errorf("stranger's removal = %v", err)
	}
	if err := f.svc.Rename(t.Context(), f.userID, p.ID, "   "); !errors.Is(err, ErrPasskeyName) {
		t.Errorf("blank name = %v", err)
	}
	if err := f.svc.Rename(t.Context(), f.userID, p.ID, " Désk "); err != nil {
		t.Errorf("rename = %v", err)
	}
	if name, err := f.svc.Remove(t.Context(), f.userID, p.ID); err != nil || name != "Désk" {
		t.Errorf("remove = %q, %v", name, err)
	}
}

func TestPasskeys_RemovingAllBeatsAnAddUnderWay(t *testing.T) {
	f := newPasskeyFixture(t)
	users, keys := store.NewUserStore(f.db), store.NewPasskeyStore(f.db)
	for name, removeAll := range map[string]func(context.Context) error{
		"remove passkeys": func(ctx context.Context) error { _, err := keys.DeleteAll(ctx, f.userID); return err },
		"revoke credentials": func(ctx context.Context) error {
			_, err := users.RevokeCredentials(ctx, f.userID)
			return err
		},
	} {
		for range 15 {
			options, err := f.svc.BeginAdd(t.Context(), f.userID)
			creation := f.device.Create(t, encoded(t, options, err))
			var wg sync.WaitGroup
			wg.Go(func() { _, _ = f.svc.FinishAdd(context.Background(), f.userID, "Laptop", creation) })
			wg.Go(func() {
				if err := removeAll(context.Background()); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			})
			wg.Wait()
			if n, err := keys.Count(t.Context(), f.userID); err != nil || n != 0 {
				t.Fatalf("%s left %d passkeys, %v", name, n, err)
			}
		}
	}
}

func TestPasskeys_RemovedMeanwhileIsNotACopy(t *testing.T) {
	f := newPasskeyFixture(t)
	p := f.add(t)
	if _, err := f.svc.Remove(t.Context(), f.userID, p.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.NewPasskeyStore(f.db).RecordUse(t.Context(), p.ID, 1, false); ok || !errors.Is(err, store.ErrPasskeyNotFound) {
		t.Errorf("record use of a removed passkey = %v, %v", ok, err)
	}
}
