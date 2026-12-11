package service

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	// LoginFreeFailures is how many wrong passwords an identifier gets before each further one locks it out.
	LoginFreeFailures = 10
	// A run of failures ends after this long without one.
	loginFailureDecay   = time.Hour
	loginLockoutFirst   = time.Minute
	loginLockoutCeiling = time.Hour
)

// LoginThrottledError refuses a sign-in without checking the password.
type LoginThrottledError struct{ RetryAfter time.Duration }

func (e *LoginThrottledError) Error() string {
	return fmt.Sprintf("too many failed sign-ins for this account; try again in %s", RetryAfterText(e.RetryAfter))
}

// RetryAfterText rounds d up to whole minutes for people.
func RetryAfterText(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute)
	if m <= 1 {
		return "a minute"
	}
	return fmt.Sprintf("%d minutes", m)
}

// LoginKey is what a sign-in names its account by: an email for a password, a username for LDAP.
type LoginKey struct {
	Email    string
	Username string
}

func PasswordLoginKey(email string) LoginKey {
	return LoginKey{Email: strings.ToLower(strings.TrimSpace(email))}
}

func LDAPLoginKey(username string) LoginKey {
	return LoginKey{Username: strings.ToLower(strings.TrimSpace(username))}
}

// Identifier keeps the two kinds apart, so an LDAP username can't spend a password login's budget.
func (k LoginKey) Identifier() string {
	if k.Username != "" {
		return "ldap:" + k.Username
	}
	return "password:" + k.Email
}

// LoginTrip is a failure that started a lockout; User is the account it protects, nil when the name has none.
type LoginTrip struct {
	LockedFor time.Duration
	User      *model.User
}

// LoginThrottleService caps wrong passwords per account across every client IP and instance: LoginFreeFailures
// free, then a lockout that doubles with each further failure up to an hour. A nil service throttles nothing, for
// handler tests that wire only the services they use.
type LoginThrottleService struct {
	failures *store.LoginFailureStore
	users    *store.UserStore
	email    *EmailService
}

func NewLoginThrottleService(failures *store.LoginFailureStore, users *store.UserStore, email *EmailService) *LoginThrottleService {
	return &LoginThrottleService{failures: failures, users: users, email: email}
}

// Check returns a *LoginThrottledError while key is locked out. A failed lookup lets the sign-in through: the
// per-IP limit still applies, and refusing every sign-in on a database blip would lock everyone out.
func (s *LoginThrottleService) Check(ctx context.Context, key LoginKey) error {
	if s == nil {
		return nil
	}
	until, err := s.failures.LockedUntil(ctx, key.Identifier())
	if err != nil {
		slog.Error("login throttle: check", "error", err)
		return nil
	}
	if until.IsZero() {
		return nil
	}
	return &LoginThrottledError{RetryAfter: time.Until(until)}
}

// Failed counts a wrong password. Past LoginFreeFailures it locks key out and returns the trip; the first lockout of
// a run also mails the account's owner.
func (s *LoginThrottleService) Failed(ctx context.Context, key LoginKey) (*LoginTrip, error) {
	if s == nil {
		return nil, nil
	}
	n, err := s.failures.RecordFailure(ctx, key.Identifier(), loginFailureDecay)
	if err != nil || n <= LoginFreeFailures {
		return nil, err
	}
	lock := min(loginLockoutFirst<<min(n-LoginFreeFailures-1, 10), loginLockoutCeiling)
	if err := s.failures.Lock(ctx, key.Identifier(), lock); err != nil {
		return nil, err
	}
	trip := &LoginTrip{LockedFor: lock, User: s.account(ctx, key)}
	if n == LoginFreeFailures+1 && trip.User != nil {
		s.notify(*trip.User)
	}
	return trip, nil
}

// Succeeded clears key's failures.
func (s *LoginThrottleService) Succeeded(ctx context.Context, key LoginKey) {
	if s == nil {
		return
	}
	if err := s.failures.Reset(ctx, key.Identifier()); err != nil {
		slog.Error("login throttle: reset", "error", err)
	}
}

func (s *LoginThrottleService) account(ctx context.Context, key LoginKey) *model.User {
	var u *model.User
	var err error
	if key.Username != "" {
		u, err = s.users.GetByUsername(ctx, key.Username)
	} else {
		u, err = s.users.GetByEmail(ctx, key.Email)
	}
	if err != nil {
		return nil
	}
	return u
}

func (s *LoginThrottleService) notify(u model.User) {
	if s.email == nil || !s.email.Enabled() {
		return
	}
	concurrency.Go("login_throttle.notice", func() {
		body := fmt.Sprintf("<p>Someone entered a wrong password for the Cloudzilla account <strong>@%s</strong> %d times "+
			"within an hour, so password sign-in is paused for a while.</p>"+
			"<p>If that wasn't you, someone may be guessing your password: change it, and turn on two-factor "+
			"authentication under Account settings → Security.</p>",
			html.EscapeString(u.Username), LoginFreeFailures+1)
		if err := s.email.SendSecurityNotice(&u, "Too many failed sign-ins to your account", body); err != nil {
			slog.Error("login throttle notice: send", "user_id", u.ID, "error", err)
		}
	})
}
