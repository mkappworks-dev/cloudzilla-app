package service_test

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// Integration tests for the IP allowlist. Each opens its own schema: an enabled
// rule in the shared one would refuse other packages' test requests.

func newAllowlistService(t *testing.T) *service.IPAllowlistService {
	t.Helper()
	stores := store.New(testutil.OpenFreshTestDB(t))
	return service.NewIPAllowlistService(stores.IPAllowlist, service.NewIPAllowlistGate(stores.IPAllowlist.EnabledCIDRs))
}

func enabledCIDRs(t *testing.T, svc *service.IPAllowlistService) []string {
	t.Helper()
	rules, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var out []string
	for _, r := range rules {
		if r.Enabled {
			out = append(out, r.CIDR)
		}
	}
	return out
}

func TestIPAllowlistService_RefusesChangesThatBlockTheRequester(t *testing.T) {
	ctx := context.Background()
	svc := newAllowlistService(t)
	me := netip.MustParseAddr("203.0.113.9")

	if _, err := svc.Add(ctx, "198.51.100.0/24", "", me); !errors.Is(err, service.ErrAllowlistBlocksRequest) {
		t.Fatalf("first rule not covering me: err = %v, want ErrAllowlistBlocksRequest", err)
	}
	if got := enabledCIDRs(t, svc); len(got) != 0 {
		t.Fatalf("a refused add was kept: %v", got)
	}

	mine, err := svc.Add(ctx, "::ffff:203.0.113.0/120", "office", me)
	if err != nil {
		t.Fatalf("add a rule covering me: %v", err)
	}
	if mine.CIDR != "203.0.113.0/24" || mine.Label != "office" || !mine.Enabled {
		t.Errorf("rule = %+v", mine)
	}
	if _, err := svc.Add(ctx, "203.0.113.0/24", "", me); !errors.Is(err, service.ErrAllowlistDuplicate) {
		t.Errorf("duplicate: err = %v", err)
	}
	other, err := svc.Add(ctx, "198.51.100.0/24", "", me)
	if err != nil {
		t.Fatalf("add a second rule while covered: %v", err)
	}

	for name, change := range map[string]func() error{
		"disable": func() error { _, err := svc.SetEnabled(ctx, mine.ID, false, me); return err },
		"delete":  func() error { _, err := svc.Delete(ctx, mine.ID, me); return err },
		"delete, mapped": func() error {
			_, err := svc.Delete(ctx, mine.ID, netip.MustParseAddr("::ffff:203.0.113.9"))
			return err
		},
	} {
		if err := change(); !errors.Is(err, service.ErrAllowlistBlocksRequest) {
			t.Errorf("%s: err = %v, want ErrAllowlistBlocksRequest", name, err)
		}
	}
	if got := enabledCIDRs(t, svc); len(got) != 2 {
		t.Fatalf("refused changes were kept: enabled = %v", got)
	}

	// Disabling or deleting every other rule leaves me covered; disabling the last one turns the list off.
	if _, err := svc.Delete(ctx, other.ID, me); err != nil {
		t.Errorf("delete a rule that doesn't cover me: %v", err)
	}
	if _, err := svc.SetEnabled(ctx, mine.ID, false, me); err != nil {
		t.Errorf("disable the last rule: %v", err)
	}
	if _, err := svc.SetEnabled(ctx, mine.ID, true, netip.MustParseAddr("198.51.100.1")); !errors.Is(err, service.ErrAllowlistBlocksRequest) {
		t.Errorf("enable a rule that leaves the requester out: err = %v", err)
	}
	if _, err := svc.SetEnabled(ctx, 999999, true, me); !errors.Is(err, service.ErrAllowlistRuleNotFound) {
		t.Errorf("missing rule: err = %v", err)
	}
}

func TestIPAllowlistService_NoRequesterSkipsTheCheck(t *testing.T) {
	ctx := context.Background()
	svc := newAllowlistService(t)
	a, err := svc.Add(ctx, "198.51.100.0/24", "", netip.Addr{})
	if err != nil {
		t.Fatalf("cz-admin add: %v", err)
	}
	if _, err := svc.Add(ctx, "2001:db8::/32", "v6", netip.Addr{}); err != nil {
		t.Fatalf("cz-admin add v6: %v", err)
	}
	if _, err := svc.SetEnabled(ctx, a.ID, false, netip.Addr{}); err != nil {
		t.Fatalf("cz-admin disable: %v", err)
	}
	disabled, err := svc.DisableAll(ctx)
	if err != nil || len(disabled) != 1 || disabled[0].CIDR != "2001:db8::/32" {
		t.Fatalf("DisableAll = %+v, %v; want the one enabled rule", disabled, err)
	}
	if got := enabledCIDRs(t, svc); len(got) != 0 {
		t.Errorf("enabled after DisableAll: %v", got)
	}
}

// Two changes that are each safe alone, but together would block the requester,
// must not both pass the check.
func TestIPAllowlistService_ConcurrentChangesTakeTurns(t *testing.T) {
	ctx := context.Background()
	svc := newAllowlistService(t)
	me := netip.MustParseAddr("203.0.113.9")
	a, err := svc.Add(ctx, "203.0.113.0/24", "", me)
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Add(ctx, "203.0.113.9", "", me)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, "198.51.100.0/24", "", me); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, id := range []int64{a.ID, b.ID} {
			wg.Go(func() { _, errs[i] = svc.SetEnabled(ctx, id, false, me) })
		}
		wg.Wait()
		if errs[0] == nil && errs[1] == nil {
			t.Fatal("both disables passed; the requester is now blocked")
		}
		for _, id := range []int64{a.ID, b.ID} {
			if _, err := svc.SetEnabled(ctx, id, true, me); err != nil {
				t.Fatal(err)
			}
		}
	}
}
