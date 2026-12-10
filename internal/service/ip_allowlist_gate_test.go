package service

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestParseAllowlistRule(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		err      error
	}{
		{in: "203.0.113.0/24", want: "203.0.113.0/24"},
		{in: " 203.0.113.77/24 ", want: "203.0.113.0/24"},
		{in: "203.0.113.7", want: "203.0.113.7/32"},
		{in: "2001:db8::/32", want: "2001:db8::/32"},
		{in: "2001:DB8::1", want: "2001:db8::1/128"},
		{in: "::ffff:203.0.113.7", want: "203.0.113.7/32"},
		{in: "::ffff:203.0.113.0/120", want: "203.0.113.0/24"},
		{in: "0.0.0.0/0", err: ErrAllowlistAllAddresses},
		{in: "::/0", err: ErrAllowlistAllAddresses},
		{in: "::ffff:0.0.0.0/96", err: ErrAllowlistAllAddresses},
		{in: "", err: ErrInvalidAllowlistRule},
		{in: "example.com", err: ErrInvalidAllowlistRule},
		{in: "203.0.113.0/33", err: ErrInvalidAllowlistRule},
		{in: "fe80::1%eth0", err: ErrInvalidAllowlistRule},
	} {
		got, err := ParseAllowlistRule(tc.in)
		if tc.err != nil {
			if !errors.Is(err, tc.err) {
				t.Errorf("%q: err = %v, want %v", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || got.String() != tc.want {
			t.Errorf("%q = %v, %v; want %s", tc.in, got, err, tc.want)
		}
	}
}

func TestAllowlistAllows(t *testing.T) {
	rules := []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32")}
	for addr, want := range map[string]bool{
		"203.0.113.9":        true,
		"::ffff:203.0.113.9": true,
		"198.51.100.1":       false,
		"2001:db8::5":        true,
		"2001:db9::5":        false,
	} {
		if got := allowlistAllows(rules, netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
	if allowlistAllows(rules, netip.Addr{}) {
		t.Error("the zero address is allowed")
	}
	if !allowlistAllows(nil, netip.MustParseAddr("198.51.100.1")) {
		t.Error("no enabled rule must mean no restriction")
	}
}

type fakeAllowlistLoad struct {
	cidrs []string
	err   error
	calls int
}

func (f *fakeAllowlistLoad) load(context.Context) ([]string, error) {
	f.calls++
	return f.cidrs, f.err
}

func newTestGate(f *fakeAllowlistLoad) (*IPAllowlistGate, *time.Time) {
	g := NewIPAllowlistGate(f.load)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	return g, &now
}

func TestIPAllowlistGate_CachesAndFollowsChanges(t *testing.T) {
	ctx := context.Background()
	f := &fakeAllowlistLoad{cidrs: []string{"203.0.113.0/24"}}
	g, now := newTestGate(f)
	outside := netip.MustParseAddr("198.51.100.1")

	if ok, err := g.Allows(ctx, outside); ok || err != nil {
		t.Fatalf("outside = %v, %v; want refused", ok, err)
	}
	f.cidrs = nil
	*now = now.Add(IPAllowlistCacheTTL - time.Second)
	if ok, _ := g.Allows(ctx, outside); ok {
		t.Error("the rules were read again before the cache time")
	}
	if f.calls != 1 {
		t.Errorf("loads = %d, want 1", f.calls)
	}
	*now = now.Add(time.Second)
	if ok, _ := g.Allows(ctx, outside); !ok {
		t.Error("a change wasn't followed after the cache time")
	}

	f.cidrs = []string{"203.0.113.0/24"}
	g.Invalidate()
	if ok, _ := g.Allows(ctx, outside); ok {
		t.Error("Invalidate didn't make the next check read the rules")
	}
}

func TestIPAllowlistGate_DatabaseErrors(t *testing.T) {
	ctx := context.Background()
	outside, inside := netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("203.0.113.9")

	t.Run("never loaded", func(t *testing.T) {
		f := &fakeAllowlistLoad{err: errors.New("db down")}
		g, now := newTestGate(f)
		if _, err := g.Allows(ctx, inside); !errors.Is(err, ErrAllowlistUnavailable) {
			t.Fatalf("err = %v, want ErrAllowlistUnavailable", err)
		}
		if _, err := g.Allows(ctx, inside); !errors.Is(err, ErrAllowlistUnavailable) || f.calls != 1 {
			t.Errorf("err = %v after %d loads; want no retry within %v", err, f.calls, ipAllowlistRetryAfterFailure)
		}
		f.err, f.cidrs = nil, []string{"203.0.113.0/24"}
		*now = now.Add(ipAllowlistRetryAfterFailure)
		if ok, err := g.Allows(ctx, inside); !ok || err != nil {
			t.Errorf("after recovery = %v, %v; want allowed", ok, err)
		}
	})

	t.Run("keeps the last rules", func(t *testing.T) {
		f := &fakeAllowlistLoad{cidrs: []string{"203.0.113.0/24"}}
		g, now := newTestGate(f)
		_, _ = g.Allows(ctx, inside)
		f.err = errors.New("db down")
		*now = now.Add(IPAllowlistCacheTTL)
		if ok, err := g.Allows(ctx, outside); ok || err != nil {
			t.Errorf("outside = %v, %v; want refused by the last rules", ok, err)
		}
		if ok, err := g.Allows(ctx, inside); !ok || err != nil {
			t.Errorf("inside = %v, %v; want allowed by the last rules", ok, err)
		}
		if f.calls != 2 {
			t.Errorf("loads = %d, want 2: a failed reload waits out the cache time too", f.calls)
		}
	})
}
