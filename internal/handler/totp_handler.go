package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const totpPendingCookieName = "cz_totp_pending"

func (h *Handler) SetupTOTP(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	secret, _, err := h.Services.TOTP.Generate(claims.Username, "Cloudzilla")
	if err != nil {
		http.Redirect(w, r, "/settings?profile_error=totp_setup_failed#security", http.StatusSeeOther)
		return
	}
	err = h.Services.TOTP.StoreSecret(r.Context(), claims.UserID, secret)
	if errors.Is(err, service.ErrTOTPEnabled) {
		http.Redirect(w, r, "/settings?profile_error=totp_already_on#security", http.StatusSeeOther)
		return
	}
	if err != nil {
		http.Redirect(w, r, "/settings?profile_error=totp_setup_failed#security", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/settings#security", http.StatusSeeOther)
}

func (h *Handler) EnableTOTP(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	secret := r.FormValue("secret")
	code := r.FormValue("code")
	if secret == "" || code == "" {
		refuseSettingsForm(w, r, totpEnableFormError, "security", "totp_missing_fields")
		return
	}
	// A code enrolled from a stolen session would lock the owner out at their next sign-in.
	if _, err := h.Services.Reauth.Confirm(r.Context(), claims.UserID, withSignInCode(r, service.Confirmation{Password: r.FormValue("password"), OneTimeCode: r.FormValue("email_code"), Passkey: r.FormValue("passkey")})); err != nil {
		redirectReauthRefusal(w, r, claims.UserID, err, totpEnableFormError, "security")
		return
	}

	rawCodes, err := h.Services.TOTP.Enable(r.Context(), claims.UserID, secret, code)
	if errors.Is(err, service.ErrTOTPEnabled) {
		refuseSettingsForm(w, r, totpEnableFormError, "security", "totp_already_on")
		return
	}
	if err != nil {
		refuseSettingsForm(w, r, totpEnableFormError, "security", "totp_invalid_code")
		return
	}

	h.setSettingsFlash(w, backupCodesCookieName, strings.Join(rawCodes, ","))
	redirectAfterSave(w, r, "/settings#security")
}

const (
	totpEnableFormError  = "#totp-enable-form-error"
	totpDisableFormError = "#totp-disable-form-error"
)

func (h *Handler) DisableTOTP(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	code, passkey := r.FormValue("code"), r.FormValue("passkey")
	if code == "" && passkey == "" {
		refuseSettingsForm(w, r, totpDisableFormError, "security", "totp_missing_code")
		return
	}
	u, err := h.Services.Reauth.Confirm(r.Context(), claims.UserID, confirmationFrom(r))
	if err != nil {
		redirectReauthRefusal(w, r, claims.UserID, err, totpDisableFormError, "security")
		return
	}
	// Confirm checks the code only for an account that has 2FA on.
	if passkey == "" && !u.TOTPEnabled {
		refuseSettingsForm(w, r, totpDisableFormError, "security", "totp_invalid_code")
		return
	}
	if err := h.Services.TOTP.TurnOff(r.Context(), claims.UserID); err != nil {
		slog.Error("turn off two-factor", "user_id", claims.UserID, "error", err)
		refuseSettingsForm(w, r, totpDisableFormError, "security", "reauth_error")
		return
	}
	redirectAfterSave(w, r, "/settings#security")
}

func (h *Handler) VerifyTOTP(w http.ResponseWriter, r *http.Request) {
	next := r.FormValue("next")
	loginURL := view.WithNext("/login", next)
	pendingCookie, err := r.Cookie(totpPendingCookieName)
	if err != nil {
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
		return
	}

	userID, link, err := h.Services.TOTP.ParsePendingToken(pendingCookie.Value, h.Cfg.Auth.JWTSecret)
	if err != nil {
		http.SetCookie(w, &http.Cookie{
			Name: totpPendingCookieName, Value: "", MaxAge: -1, Path: "/", HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure,
		})
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
		return
	}

	u, err := h.Services.TOTP.StoreGetUser(r.Context(), userID)
	if err != nil {
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
		return
	}

	refuse := func(msg string) {
		data := h.totpVerifyData(r, userID, next)
		data.Error, data.BackupCode = msg, r.PostForm.Has("backup_code")
		h.render(w, r, pages.TOTPVerify(data))
	}
	var detail map[string]any
	if answer := r.FormValue("passkey"); answer != "" {
		if err := h.Services.Passkey.Check(r.Context(), model.PasskeySecondFactor, userID, answer); err != nil {
			status, msg := passkeyRefusal(err)
			if status == http.StatusInternalServerError {
				slog.Error("two-factor sign-in with a passkey", "user_id", userID, "error", err)
			}
			refuse(msg)
			return
		}
		detail = map[string]any{"second_factor": "passkey"}
	} else if err := h.Services.Reauth.CheckSecondFactor(r.Context(), userID, r.FormValue("code"), r.FormValue("backup_code")); err != nil {
		msg := "Invalid code. Please try again."
		if r.PostForm.Has("backup_code") {
			msg = "That backup code is wrong or was used before. Each one works once."
		}
		switch {
		case errors.Is(err, service.ErrCodeUsed):
			msg = "Each code works once. Wait for the next one in your authenticator app."
		case errors.Is(err, service.ErrReauthThrottled):
			msg = tooManyCodes(h.passkeyOriginFor(r, userID) != "")
			slog.Warn("two-factor sign-in throttled", "user_id", userID)
		case !errors.Is(err, service.ErrReauthFailed):
			slog.Error("two-factor sign-in", "user_id", userID, "error", err)
			msg = "Something went wrong. Please try again."
		}
		refuse(msg)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name: totpPendingCookieName, Value: "", MaxAge: -1, Path: "/", HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure,
	})
	// Minted before the link completes, so a suspended account changes nothing.
	fullToken, err := h.Services.User.GenerateTokenForUser(r.Context(), userID)
	if errors.Is(err, service.ErrAccountSuspended) {
		refuse(accountSuspendedMessage)
		return
	}
	if err != nil {
		http.Error(w, "failed to create session", http.StatusInternalServerError)
		return
	}
	// The OAuth identity was the first factor only because it matched this
	// account's address; if the link no longer holds, neither does the sign-in.
	if link != nil {
		if err := h.completeOAuthLink(r, *link); err != nil {
			if !errors.Is(err, service.ErrOAuthAccountExists) {
				slog.Error("complete oauth link after totp", "user_id", userID, "error", err)
			}
			refuse("Your account changed while you were signing in with Google. Sign in again.")
			return
		}
	}

	h.startSession(w, r, u, fullToken, next, detail)
}

func tooManyCodes(passkey bool) string {
	if passkey {
		return "Too many incorrect codes. Try again in 15 minutes, or use a passkey now."
	}
	return "Too many incorrect codes. Try again in 15 minutes."
}
