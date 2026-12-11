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

// LoginFreeFailures is how many wrong passwords an identifier gets before each further one locks it out.
const LoginFreeFailures = 10

// A run of failures ends after an hour without one.
const loginFailureDecay = time.Hour

var loginLockout = store.LoginLockout{Free: LoginFreeFailures, First: time.Minute, Ceiling: time.Hour}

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

// LoginTrip is a failure that started a lockout. User is the account it protects: nil when the email has no account,
// and always for LDAP, whose username needn't match a local one.
type LoginTrip struct {
	LockedFor time.Duration
	User      *model.User
}

// LoginAttempt is a claimed sign-in attempt, from Begin.
type LoginAttempt struct {
	key LoginKey
	n   int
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

// Begin claims an attempt for key before its password is checked, or returns a *LoginThrottledError during a
// lockout. An attempt past the free ones locks key as it is counted, so concurrent attempts are refused while it is checked.
// A database error lets the sign-in through uncounted: the per-IP limit still applies, and refusing every sign-in on
// a blip would lock everyone out.
func (s *LoginThrottleService) Begin(ctx context.Context, key LoginKey) (*LoginAttempt, error) {
	if s == nil {
		return &LoginAttempt{key: key}, nil
	}
	n, err := s.failures.ClaimAttempt(ctx, key.Identifier(), loginFailureDecay, loginLockout)
	if err != nil {
		slog.Error("login throttle: claim", "error", err)
		return &LoginAttempt{key: key}, nil
	}
	if n == 0 {
		until, err := s.failures.LockedUntil(ctx, key.Identifier())
		if err != nil {
			slog.Error("login throttle: locked until", "error", err)
		}
		return nil, &LoginThrottledError{RetryAfter: max(time.Until(until), time.Second)}
	}
	return &LoginAttempt{key: key, n: n}, nil
}

// Failed reports the lockout a failed attempt started, if any; the first of a run also mails the account's owner.
func (s *LoginThrottleService) Failed(ctx context.Context, a *LoginAttempt) *LoginTrip {
	lock := loginLockout.For(a.n)
	if s == nil || lock == 0 {
		return nil
	}
	trip := &LoginTrip{LockedFor: lock}
	if a.key.Username == "" {
		if u, err := s.users.GetByEmail(ctx, a.key.Email); err == nil {
			trip.User = u
		}
	}
	if a.n == LoginFreeFailures+1 && trip.User != nil {
		s.notify(*trip.User)
	}
	return trip
}

// Succeeded clears key's failures and any lockout: after a right password, or a password reset.
func (s *LoginThrottleService) Succeeded(ctx context.Context, key LoginKey) {
	if s == nil {
		return
	}
	if err := s.failures.Reset(ctx, key.Identifier()); err != nil {
		slog.Error("login throttle: reset", "error", err)
	}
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
