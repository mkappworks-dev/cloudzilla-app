// Package adminmode carries a superadmin's time-boxed admin mode through a request context. The state names the one
// user it widens access for, so a permission check run for anyone else in the same request (a notification recipient, a
// webhook target) is unchanged.
package adminmode

import (
	"context"
	"sync/atomic"
	"time"
)

type ctxKey struct{}

type State struct {
	userID    int64
	expiresAt time.Time
	used      atomic.Bool
	refused   atomic.Int64
}

// The returned state is for the audit middleware, which reads it once the handler is done.
func With(ctx context.Context, userID int64, expiresAt time.Time) (context.Context, *State) {
	st := &State{userID: userID, expiresAt: expiresAt}
	return context.WithValue(ctx, ctxKey{}, st), st
}

func FromContext(ctx context.Context) *State {
	st, _ := ctx.Value(ctxKey{}).(*State)
	return st
}

func (s *State) UserID() int64        { return s.userID }
func (s *State) ExpiresAt() time.Time { return s.expiresAt }

func (s *State) Used() bool { return s.used.Load() }

// Refuse records the status of a refusal that is answered 200, as htmx form errors are, so the audit entry doesn't read
// as a success.
func Refuse(ctx context.Context, status int) {
	if st := FromContext(ctx); st != nil {
		st.refused.Store(int64(status))
	}
}

// Refused is 0 when nothing was refused that way.
func (s *State) Refused() int { return int(s.refused.Load()) }

// Call it only after the ordinary check has failed, so Used means the request would have been refused without admin
// mode.
func Override(ctx context.Context, userID int64) bool {
	st := FromContext(ctx)
	if st == nil || st.userID != userID {
		return false
	}
	st.used.Store(true)
	return true
}

// Active is Override without the record, for a check that only shows what admin mode would allow.
func Active(ctx context.Context, userID int64) bool {
	st := FromContext(ctx)
	return st != nil && st.userID == userID
}

// Without is for a check that admin mode must not widen.
func Without(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, (*State)(nil))
}
