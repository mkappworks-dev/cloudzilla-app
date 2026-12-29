package middleware

import (
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimit allows each client IPv4 address or IPv6 /64 limit requests per
// fixed window on the routes it wraps. Counts live in this process, so each
// instance of a multi-instance deployment enforces its own budget.
func RateLimit(limit int, window time.Duration) func(http.Handler) http.Handler {
	return newRateLimiter(limit, window, time.Now).middleware
}

type rateLimiter struct {
	limit   int
	counter *fixedWindow
}

func newRateLimiter(limit int, window time.Duration, now func() time.Time) *rateLimiter {
	return &rateLimiter{limit: limit, counter: newFixedWindow(window, now)}
}

func (l *rateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, reset, ok := l.counter.take(rateLimitKey(r), l.limit); !ok {
			setRetryAfter(w, reset.Sub(l.counter.now()))
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}` + "\n"))
				return
			}
			http.Error(w, "Too many attempts. Try again later.", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type UserLimiter struct {
	limit   int
	counter *fixedWindow
}

func NewUserLimiter(limit int, window time.Duration) *UserLimiter {
	return newUserLimiter(limit, window, time.Now)
}

func newUserLimiter(limit int, window time.Duration, now func() time.Time) *UserLimiter {
	return &UserLimiter{limit: limit, counter: newFixedWindow(window, now)}
}

// Middleware must run after the auth middleware; a request without claims passes.
func (l *UserLimiter) Middleware(onLimited http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if claims, ok := ClaimsFromContext(r.Context()); ok {
				if _, reset, allowed := l.counter.take(userKey(claims), l.limit); !allowed {
					setRetryAfter(w, reset.Sub(l.counter.now()))
					onLimited(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func userKey(claims Claims) string { return "user:" + strconv.FormatInt(claims.UserID, 10) }

// PersonKey names the account, or the address of somebody signed out, that a per-person limit counts.
func PersonKey(r *http.Request) string {
	if claims, ok := ClaimsFromContext(r.Context()); ok {
		return userKey(claims)
	}
	return "ip:" + rateLimitKey(r)
}

func PersonRateLimit(limit int, window time.Duration, onLimited http.HandlerFunc) func(http.Handler) http.Handler {
	users, addresses := NewUserLimiter(limit, window).Middleware(onLimited), RateLimit(limit, window)
	return func(next http.Handler) http.Handler {
		signedIn, signedOut := users(next), addresses(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := ClaimsFromContext(r.Context()); ok {
				signedIn.ServeHTTP(w, r)
			} else {
				signedOut.ServeHTTP(w, r)
			}
		})
	}
}

func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
}

// An IPv6 /64 is one subscriber, who could otherwise rotate through its addresses.
func rateLimitKey(r *http.Request) string {
	ip := RemoteIP(r)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if addr = addr.Unmap(); addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

type fixedWindow struct {
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	windows map[string]*rateWindow
	swept   time.Time
}

type rateWindow struct {
	start time.Time
	count int
}

func newFixedWindow(window time.Duration, now func() time.Time) *fixedWindow {
	return &fixedWindow{window: window, now: now, windows: map[string]*rateWindow{}}
}

// ok is false, and nothing is charged, once the window's limit is spent.
func (c *fixedWindow) take(key string, limit int) (remaining int, reset time.Time, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if now.Sub(c.swept) >= c.window {
		for k, w := range c.windows {
			if now.Sub(w.start) >= c.window {
				delete(c.windows, k)
			}
		}
		c.swept = now
	}
	w, found := c.windows[key]
	if !found || now.Sub(w.start) >= c.window {
		w = &rateWindow{start: now}
		c.windows[key] = w
	}
	reset = w.start.Add(c.window)
	if w.count >= limit {
		return 0, reset, false
	}
	w.count++
	return limit - w.count, reset, true
}

func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
