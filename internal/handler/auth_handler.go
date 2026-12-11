package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, token, err := h.throttledLogin(r, service.PasswordLoginKey(req.Email), func() (*model.User, string, error) {
		return h.Services.User.Authenticate(r.Context(), req.Email, req.Password)
	})
	if throttled, ok := loginThrottled(w, err); ok {
		writeError(w, http.StatusTooManyRequests, throttled.Error())
		return
	}
	if errors.Is(err, service.ErrAccountSuspended) {
		writeError(w, http.StatusForbidden, "account_suspended")
		return
	}
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if !user.IsSuperadmin && !user.IsInvited && !h.Services.SiteSetting.AllowLogin(r.Context()) {
		writeError(w, http.StatusForbidden, "login is currently disabled")
		return
	}

	totpEnabled, _, err := h.Services.TOTP.GetUserTOTPState(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	// No code is accepted here on purpose: API clients of TOTP users sign in with a personal access token.
	if totpEnabled {
		writeError(w, http.StatusUnauthorized, "totp_required")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     h.Cfg.Auth.CookieName,
		Value:    token,
		HttpOnly: true,
		Secure:   h.Cfg.Auth.CookieSecure,
		Path:     "/",
		Expires:  time.Now().Add(h.Cfg.Auth.JWTExpiry),
		SameSite: http.SameSiteLaxMode,
	})

	h.Services.AuditLog.Record(r.Context(), r, user.ID, user.Username, model.AuditActionLogin, "user", user.ID, user.Username, nil)

	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  user,
	})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		h.endAdminMode(w, r, claims)
	} else {
		h.setAdminModeCookie(w, "", time.Time{})
	}
	h.setDeviceCookie(w, 0, "", -1)
	http.SetCookie(w, &http.Cookie{
		Name:     h.Cfg.Auth.CookieName,
		Value:    "",
		HttpOnly: true,
		Secure:   h.Cfg.Auth.CookieSecure,
		Path:     "/",
		MaxAge:   -1,
	})
	switch {
	// Checked first: HTMX form posts send the form Content-Type too, and fetch follows a 303 silently.
	case r.Header.Get("HX-Request") == "true":
		w.Header().Set("HX-Redirect", "/")
		w.WriteHeader(http.StatusNoContent)
	case isFormEncoded(r):
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
