package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	// IPAllowlistCacheTTL is how long a server keeps the rules before reading them again, so a change made
	// elsewhere (another replica, cz-admin) takes effect within it.
	IPAllowlistCacheTTL    = 10 * time.Second
	ipAllowlistLoadTimeout = 3 * time.Second
	// A server that has never loaded the rules retries this often, not on every request, while the database is down.
	ipAllowlistRetryAfterFailure = time.Second
	ipAllowlistLabelMax          = 100
)

var (
	ErrInvalidAllowlistRule   = errors.New("not an IP address or CIDR range")
	ErrAllowlistAllAddresses  = errors.New("a /0 range allows every address; disable the rules instead")
	ErrAllowlistLabelTooLong  = fmt.Errorf("the label is longer than %d characters", ipAllowlistLabelMax)
	ErrAllowlistDuplicate     = errors.New("that range is already in the list")
	ErrAllowlistRuleNotFound  = errors.New("no such rule")
	ErrAllowlistUnavailable   = errors.New("ip allowlist: rules not loaded")
	ErrAllowlistBlocksRequest = errors.New("this change would block your own address")
)

// ParseAllowlistRule reads a CIDR, or a bare address as a single-address
// rule, and returns it masked. An IPv4-mapped IPv6 range becomes the IPv4
// range, since client addresses are unmapped before they are matched.
func ParseAllowlistRule(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	var p netip.Prefix
	if strings.Contains(s, "/") {
		var err error
		if p, err = netip.ParsePrefix(s); err != nil {
			return netip.Prefix{}, ErrInvalidAllowlistRule
		}
	} else {
		a, err := netip.ParseAddr(s)
		if err != nil || a.Zone() != "" {
			return netip.Prefix{}, ErrInvalidAllowlistRule
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
		p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	p = p.Masked()
	if p.Bits() == 0 {
		return netip.Prefix{}, ErrAllowlistAllAddresses
	}
	return p, nil
}

func parseEnabledRules(cidrs []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := ParseAllowlistRule(c)
		if err != nil {
			// Skipping a rule only narrows the list, so a bad row can't let anyone extra in.
			slog.Error("ip allowlist: skipping unreadable rule", "cidr", c, "error", err)
			continue
		}
		prefixes = append(prefixes, p)
	}
	return prefixes
}

// allowlistAllows reports whether addr may reach the Instance under the enabled
// rules. No enabled rule means no restriction.
func allowlistAllows(enabled []netip.Prefix, addr netip.Addr) bool {
	if len(enabled) == 0 {
		return true
	}
	addr = addr.Unmap()
	for _, p := range enabled {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

type allowlistSnapshot struct {
	enabled  []netip.Prefix
	loadedAt time.Time
}

// IPAllowlistGate caches the enabled rules and answers whether an address may
// reach the Instance. It is safe for concurrent use.
type IPAllowlistGate struct {
	load func(context.Context) ([]string, error)
	ttl  time.Duration
	now  func() time.Time

	snap       atomic.Pointer[allowlistSnapshot]
	refreshing sync.Mutex
	failedAt   time.Time // guarded by refreshing
}

// NewIPAllowlistGate reads the enabled CIDRs with load.
func NewIPAllowlistGate(load func(context.Context) ([]string, error)) *IPAllowlistGate {
	return &IPAllowlistGate{load: load, ttl: IPAllowlistCacheTTL, now: time.Now}
}

// Allows reports whether addr may reach the Instance. It returns
// ErrAllowlistUnavailable when the rules have never loaded; after one load, a
// database error keeps the last rules.
func (g *IPAllowlistGate) Allows(ctx context.Context, addr netip.Addr) (bool, error) {
	snap := g.current(ctx)
	if snap == nil {
		return false, ErrAllowlistUnavailable
	}
	return allowlistAllows(snap.enabled, addr), nil
}

// Invalidate makes the next check read the rules again.
func (g *IPAllowlistGate) Invalidate() {
	if s := g.snap.Load(); s != nil {
		g.snap.Store(&allowlistSnapshot{enabled: s.enabled})
	}
}

func (g *IPAllowlistGate) fresh(s *allowlistSnapshot) bool {
	return s != nil && g.now().Sub(s.loadedAt) < g.ttl
}

func (g *IPAllowlistGate) current(ctx context.Context) *allowlistSnapshot {
	s := g.snap.Load()
	if g.fresh(s) {
		return s
	}
	if s != nil {
		// Requests during a reload use the rules they have rather than queue behind it.
		if !g.refreshing.TryLock() {
			return s
		}
	} else {
		g.refreshing.Lock()
	}
	defer g.refreshing.Unlock()
	if s = g.snap.Load(); g.fresh(s) {
		return s
	}
	if s == nil && !g.failedAt.IsZero() && g.now().Sub(g.failedAt) < ipAllowlistRetryAfterFailure {
		return nil
	}
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ipAllowlistLoadTimeout)
	defer cancel()
	cidrs, err := g.load(loadCtx)
	if err != nil {
		if s == nil {
			g.failedAt = g.now()
			slog.Error("ip allowlist: can't load the rules; refusing requests until it can", "error", err)
			return nil
		}
		slog.Error("ip allowlist: can't reload the rules; keeping the last ones", "error", err)
		s = &allowlistSnapshot{enabled: s.enabled, loadedAt: g.now()}
		g.snap.Store(s)
		return s
	}
	s = &allowlistSnapshot{enabled: parseEnabledRules(cidrs), loadedAt: g.now()}
	g.snap.Store(s)
	return s
}

// IPAllowlistService changes the Instance's IP allowlist.
type IPAllowlistService struct {
	store *store.IPAllowlistStore
	gate  *IPAllowlistGate
}

func NewIPAllowlistService(s *store.IPAllowlistStore, gate *IPAllowlistGate) *IPAllowlistService {
	return &IPAllowlistService{store: s, gate: gate}
}

func (s *IPAllowlistService) List(ctx context.Context) ([]model.IPAllowlistRule, error) {
	return s.store.List(ctx)
}

// lockoutCheck refuses a change that would leave requester blocked. The zero
// Addr skips the check: cz-admin runs on the server and is how a locked-out
// operator gets back in, so it has no requester to protect.
func lockoutCheck(requester netip.Addr) store.IPAllowlistCheck {
	if !requester.IsValid() {
		return nil
	}
	return func(enabled []string) error {
		if !allowlistAllows(parseEnabledRules(enabled), requester) {
			return ErrAllowlistBlocksRequest
		}
		return nil
	}
}

// Add creates an enabled rule from cidr (see ParseAllowlistRule).
func (s *IPAllowlistService) Add(ctx context.Context, cidr, label string, requester netip.Addr) (*model.IPAllowlistRule, error) {
	p, err := ParseAllowlistRule(cidr)
	if err != nil {
		return nil, err
	}
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > ipAllowlistLabelMax {
		return nil, ErrAllowlistLabelTooLong
	}
	r := &model.IPAllowlistRule{CIDR: p.String(), Label: label, Enabled: true}
	err = s.store.Create(ctx, r, lockoutCheck(requester))
	if errors.Is(err, store.ErrIPAllowlistDuplicate) {
		return nil, ErrAllowlistDuplicate
	}
	if err != nil {
		return nil, err
	}
	s.gate.Invalidate()
	return r, nil
}

func (s *IPAllowlistService) SetEnabled(ctx context.Context, id int64, enabled bool, requester netip.Addr) (*model.IPAllowlistRule, error) {
	r, err := s.store.SetEnabled(ctx, id, enabled, lockoutCheck(requester))
	return s.changed(r, err)
}

func (s *IPAllowlistService) Delete(ctx context.Context, id int64, requester netip.Addr) (*model.IPAllowlistRule, error) {
	r, err := s.store.Delete(ctx, id, lockoutCheck(requester))
	return s.changed(r, err)
}

// DisableAll turns the allowlist off. It is cz-admin's way back in, so it has
// no lockout check.
func (s *IPAllowlistService) DisableAll(ctx context.Context) ([]model.IPAllowlistRule, error) {
	rules, err := s.store.DisableAll(ctx)
	if err != nil {
		return nil, err
	}
	s.gate.Invalidate()
	return rules, nil
}

func (s *IPAllowlistService) changed(r *model.IPAllowlistRule, err error) (*model.IPAllowlistRule, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAllowlistRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	s.gate.Invalidate()
	return r, nil
}
