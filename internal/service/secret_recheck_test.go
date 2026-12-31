package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type recheckFixture struct {
	*scanFixture
	t     *testing.T
	st    storage.Storer
	rules *SecretRuleService
}

func newRecheckFixture(t *testing.T) *recheckFixture {
	f := newScanFixture(t, defaultScanCfg)
	rules := NewSecretRuleService(f.stores.SecretRule)
	f.svc.WithRules(rules)
	return &recheckFixture{f, t, memory.NewStorage(), rules}
}

func (f *recheckFixture) scan() int {
	f.t.Helper()
	w, err := f.svc.scanHistory(context.Background(), f.repo, f.st, model.SecretScanProgress{}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return len(w.opened)
}

func (f *recheckFixture) recheck() int {
	f.t.Helper()
	alerts, err := f.alerts.Open(context.Background(), f.repo.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	closed, err := f.svc.recheckAlerts(context.Background(), f.repo.ID, f.st, alerts)
	if err != nil {
		f.t.Fatal(err)
	}
	return closed
}

func (f *recheckFixture) alert(number int) *model.SecretScanAlert {
	f.t.Helper()
	a, err := f.alerts.Get(context.Background(), FullView(f.repo), number)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *recheckFixture) blocked(a *model.SecretScanAlert) bool {
	f.t.Helper()
	settled, err := f.alerts.IsClosed(context.Background(), f.repo.ID, a.SecretHash)
	if err != nil {
		f.t.Fatal(err)
	}
	return !settled
}

func TestRecheck_ClosesAnObsoleteAlertAndTheRuleReopensIt(t *testing.T) {
	f := newRecheckFixture(t)
	ctx := context.Background()
	setRef(t, f.st, "refs/heads/main", commitFiles(t, f.st, map[string]string{"a.env": awsKey}))
	if n := f.scan(); n != 1 {
		t.Fatalf("opened %d", n)
	}
	if n := f.recheck(); n != 0 {
		t.Fatalf("a re-check without a change closed %d", n)
	}

	setMode(t, f.rules, f.repo.ID, awsRule, choice(secretscan.Off))
	if n := f.recheck(); n != 1 {
		t.Fatalf("closed %d, want 1", n)
	}
	a := f.alert(1)
	if a.Resolution != model.SecretResolutionRuleChanged || a.ResolvedBy != nil || !f.blocked(a) {
		t.Errorf("alert = %+v, blocked = %v", a, f.blocked(a))
	}
	if err := f.alerts.Reopen(ctx, a.ID, f.repo.OwnerID); !errors.Is(err, ErrSecretAlertState) {
		t.Errorf("reopen by hand: %v, want %v", err, ErrSecretAlertState)
	}

	setMode(t, f.rules, f.repo.ID, awsRule, SecretModeChoice{})
	if n := f.scan(); n != 1 {
		t.Errorf("the rule is back: %d alerts to notify of, want 1", n)
	}
	if a := f.alert(1); a.State != model.SecretAlertOpen || a.Resolution != "" {
		t.Errorf("alert = %+v, want it open", a)
	}
	if got := eventKinds(t, f.alerts, a.ID); !sameKinds(got, "found", "rule_closed", "rule_reopened", "found") {
		t.Errorf("events = %v", got)
	}
}

func TestRecheck_KeepsWhatItCannotRead(t *testing.T) {
	f := newRecheckFixture(t)
	if _, _, err := f.alerts.Record(context.Background(), f.repo.ID, finding(awsRule, awsKey),
		where("1111111111111111111111111111111111111111"), model.SecretEventFound); err != nil {
		t.Fatal(err)
	}
	setMode(t, f.rules, f.repo.ID, awsRule, choice(secretscan.Off))
	if n := f.recheck(); n != 0 || f.alert(1).State != model.SecretAlertOpen {
		t.Errorf("closed %d, state = %s", n, f.alert(1).State)
	}
}

func TestRecheck_OneRemainingLocationKeepsTheAlert(t *testing.T) {
	f := newRecheckFixture(t)
	setRef(t, f.st, "refs/heads/main", commitFiles(t, f.st, map[string]string{"a.min.js": awsKey, "b.env": awsKey}))
	f.scan()
	ignore := func(globs ...string) {
		t.Helper()
		if _, err := f.rules.SetPaths(context.Background(), f.repo.ID, SecretPathsInput{Off: globs}); err != nil {
			t.Fatal(err)
		}
	}
	ignore("*.min.js")
	if n := f.recheck(); n != 0 {
		t.Errorf("closed %d with a location left, want 0", n)
	}
	ignore("*.min.js", "*.env")
	if n := f.recheck(); n != 1 {
		t.Errorf("closed %d with every location ignored, want 1", n)
	}
}

// A rename is not a new finding, so the alert never learned of the second path.
func TestRecheck_ScanReopensAValueLeftAtAnUnrecordedPath(t *testing.T) {
	f := newRecheckFixture(t)
	first := commitFiles(t, f.st, map[string]string{"a.env": awsKey})
	setRef(t, f.st, "refs/heads/main", first)
	f.scan()
	setRef(t, f.st, "refs/heads/main", commitFiles(t, f.st, map[string]string{"b.env": awsKey}, first))
	if _, err := f.rules.SetPaths(context.Background(), f.repo.ID, SecretPathsInput{Off: []string{"a.env"}}); err != nil {
		t.Fatal(err)
	}
	c, ok, err := f.stores.SecretScan.Claim(context.Background(), time.Minute)
	if err != nil || !ok || !c.History {
		t.Fatalf("claim = %+v, ok = %v, err = %v; want a history scan", c, ok, err)
	}
	f.recheck()
	f.scan()
	if a := f.alert(1); a.State != model.SecretAlertOpen {
		t.Errorf("state = %s, want open: the value is still in b.env", a.State)
	}
}

func TestRecheck_FalsePositiveStaysClosed(t *testing.T) {
	f := newRecheckFixture(t)
	setRef(t, f.st, "refs/heads/main", commitFiles(t, f.st, map[string]string{"a.env": awsKey}))
	f.scan()
	if err := f.alerts.Close(context.Background(), f.alert(1).ID, f.repo.OwnerID, model.SecretResolutionFalsePositive); err != nil {
		t.Fatal(err)
	}
	for _, c := range []SecretModeChoice{choice(secretscan.Off), {}} {
		setMode(t, f.rules, f.repo.ID, awsRule, c)
		f.recheck()
		f.scan()
	}
	if a := f.alert(1); a.Resolution != model.SecretResolutionFalsePositive || f.blocked(a) {
		t.Errorf("alert = %+v, blocked = %v", a, f.blocked(a))
	}
}

func TestSecretScanStore_RecheckClaims(t *testing.T) {
	f := newRecheckFixture(t)
	ctx := context.Background()
	scans := f.stores.SecretScan
	claim := func(wantHistory bool) store.SecretScanClaim {
		t.Helper()
		c, ok, err := scans.Claim(ctx, time.Minute)
		if err != nil || !ok || c.History != wantHistory {
			t.Fatalf("claim = %+v, ok = %v, err = %v; want history = %v", c, ok, err, wantHistory)
		}
		return c
	}
	idle := func(what string) {
		t.Helper()
		if _, ok, _ := scans.Claim(ctx, time.Minute); ok {
			t.Fatalf("%s: claimed", what)
		}
	}
	first := claim(true)
	if err := scans.Finish(ctx, first, false); err != nil {
		t.Fatal(err)
	}
	idle("nothing due")

	setMode(t, f.rules, f.repo.ID, awsRule, choice(secretscan.Off))
	c := claim(false)
	if scan, _ := scans.State(ctx, f.repo.ID); scan.State != "done" {
		t.Errorf("a re-check shows the history scan as %q", scan.State)
	}
	setMode(t, f.rules, f.repo.ID, awsRule, choice(secretscan.Alert))
	if err := scans.MarkPending(ctx, f.repo.ID); err != nil {
		t.Fatal(err)
	}
	idle("a re-check is running")
	if err := scans.FinishRecheck(ctx, c, 3); err != nil {
		t.Fatal(err)
	}
	if r, _ := scans.Recheck(ctx, f.repo.ID); !r.Pending || r.Closed != 3 || r.FinishedAt == nil {
		t.Errorf("re-check = %+v, want the change made during it still due", r)
	}
	c = claim(true)
	if err := scans.FinishRecheck(ctx, c, 0); err != nil {
		t.Fatal(err)
	}
	idle("the scan after the re-check is running")
}
