package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// throttledLogin runs authenticate unless key is locked out, then counts a failure or clears the count. A suspended
// account passed the password check, so it counts as a success.
func (h *Handler) throttledLogin(r *http.Request, key service.LoginKey, authenticate func() (*model.User, string, error)) (*model.User, string, error) {
	ctx := r.Context()
	if err := h.Services.LoginThrottle.Check(ctx, key); err != nil {
		return nil, "", err
	}
	user, token, err := authenticate()
	if err == nil || errors.Is(err, service.ErrAccountSuspended) {
		h.Services.LoginThrottle.Succeeded(ctx, key)
		return user, token, err
	}
	trip, terr := h.Services.LoginThrottle.Failed(ctx, key)
	if terr != nil || trip == nil {
		return nil, "", err
	}
	if trip.User != nil {
		if aerr := h.Services.AuditLog.RecordNow(ctx, r, 0, "", model.AuditActionLoginThrottled, model.AuditTargetUser,
			trip.User.ID, trip.User.Username, map[string]any{"locked_seconds": int(trip.LockedFor.Seconds())}); aerr != nil {
			slog.Error("audit login lockout", "user_id", trip.User.ID, "error", aerr)
		}
	}
	return nil, "", &service.LoginThrottledError{RetryAfter: trip.LockedFor}
}

// loginThrottled reports whether err is a lockout and, for an API reply, sets Retry-After.
func loginThrottled(w http.ResponseWriter, err error) (*service.LoginThrottledError, bool) {
	var throttled *service.LoginThrottledError
	if !errors.As(err, &throttled) {
		return nil, false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(throttled.RetryAfter.Seconds())+1))
	return throttled, true
}
