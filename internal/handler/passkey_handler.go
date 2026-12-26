package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

const passkeysFormError = "#passkeys-error"

// The answer to this carries the confirmation: AddPasskey accepts nothing but the challenge made here.
func (h *Handler) PasskeyAddOptions(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), passkeysFormError) {
		return
	}
	options, err := h.Services.Passkey.BeginAdd(r.Context(), claims.UserID)
	if err != nil {
		refusePasskeyForm(w, r, claims.UserID, err)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) AddPasskey(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	name := r.FormValue("name")
	if strings.TrimSpace(name) == "" {
		name = passkeyNameFor(r.UserAgent())
	}
	p, err := h.Services.Passkey.FinishAdd(r.Context(), claims.UserID, name, []byte(r.FormValue("passkey")))
	if err != nil {
		refusePasskeyForm(w, r, claims.UserID, err)
		return
	}
	h.recordPasskey(r, claims, model.AuditActionPasskeyAdd, p.Name)
	if r.Header.Get("HX-Request") == "true" {
		redirectAfterSave(w, r, "/settings#passkeys")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": p.ID, "name": p.Name, "created_at": p.CreatedAt})
}

func (h *Handler) RenamePasskey(w http.ResponseWriter, r *http.Request) {
	h.changePasskey(w, r, func(claims middleware.Claims, id int64) error {
		return h.Services.Passkey.Rename(r.Context(), claims.UserID, id, r.FormValue("name"))
	})
}

// A POST, because htmx sends a DELETE's fields, and so the password that confirms this, in the URL.
func (h *Handler) RemovePasskey(w http.ResponseWriter, r *http.Request) {
	h.changePasskey(w, r, func(claims middleware.Claims, id int64) error {
		if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), passkeysFormError) {
			return errAnswered
		}
		name, err := h.Services.Passkey.Remove(r.Context(), claims.UserID, id)
		if err == nil {
			h.recordPasskey(r, claims, model.AuditActionPasskeyRemove, name)
		}
		return err
	})
}

var errAnswered = errors.New("the response is already written")

func (h *Handler) changePasskey(w http.ResponseWriter, r *http.Request, change func(middleware.Claims, int64) error) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey id")
		return
	}
	if err := change(claims, id); err != nil {
		if !errors.Is(err, errAnswered) {
			refusePasskeyForm(w, r, claims.UserID, err)
		}
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		redirectAfterSave(w, r, "/settings#passkeys")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) recordPasskey(r *http.Request, claims middleware.Claims, action, name string) {
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, action, model.AuditTargetUser, claims.UserID, claims.Username,
		map[string]any{"passkey": name})
}

func passkeyRefusal(err error) (int, string) {
	switch {
	case errors.Is(err, service.ErrPasskeysOff):
		return http.StatusConflict, "Passkeys aren't available on this instance."
	case errors.Is(err, service.ErrPasskeyLimit):
		return http.StatusConflict, "You can have at most " + strconv.Itoa(model.MaxPasskeysPerUser) + " passkeys. Remove one first."
	case errors.Is(err, service.ErrPasskeyExists):
		return http.StatusConflict, "This passkey is already registered."
	case errors.Is(err, service.ErrPasskeyUnsupported):
		return http.StatusUnprocessableEntity, "This security key can't be used: it can't store a passkey, or can't check that it's you with a PIN or fingerprint."
	case errors.Is(err, service.ErrPasskeyName):
		return http.StatusUnprocessableEntity, "Give the passkey a name of 1 to 100 characters."
	case errors.Is(err, service.ErrPasskeyNotFound):
		return http.StatusNotFound, "That passkey is already gone."
	case errors.Is(err, service.ErrNoPasskeys):
		return http.StatusConflict, "This account has no passkey for this address."
	case errors.Is(err, service.ErrPasskeyFailed):
		return http.StatusForbidden, "That passkey wasn't accepted. Try again."
	}
	return http.StatusInternalServerError, "Something went wrong. Please try again."
}

func refusePasskeyForm(w http.ResponseWriter, r *http.Request, userID int64, err error) {
	status, msg := passkeyRefusal(err)
	if status == http.StatusInternalServerError {
		slog.Error("passkey request", "user_id", userID, "error", err)
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, passkeysFormError, msg)
		return
	}
	writeError(w, status, msg)
}

const (
	passkeyNonceCookie = "cz_passkey"
	passkeySignInPath  = "/auth/passkey"
)

func (h *Handler) setPasskeyNonce(w http.ResponseWriter, nonce string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: passkeyNonceCookie, Value: nonce, MaxAge: maxAge, Path: passkeySignInPath,
		HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) PasskeySignInOptions(w http.ResponseWriter, r *http.Request) {
	options, nonce, err := h.Services.Passkey.BeginSignIn(r.Context())
	if err != nil {
		status, msg := passkeyRefusal(err)
		if status == http.StatusInternalServerError {
			slog.Error("passkey sign-in options", "error", err)
		}
		writeError(w, status, msg)
		return
	}
	h.setPasskeyNonce(w, nonce, int(service.PasskeyChallengeTTL.Seconds()))
	writeJSON(w, http.StatusOK, options)
}

// No TOTP step follows: the device verified the user, so the passkey is two factors by itself.
func (h *Handler) PasskeySignIn(w http.ResponseWriter, r *http.Request) {
	next := r.FormValue("next")
	refuse := func(msg string) { h.renderLoginError(w, r, next, msg) }

	var nonce string
	if c, err := r.Cookie(passkeyNonceCookie); err == nil {
		nonce = c.Value
	}
	h.setPasskeyNonce(w, "", -1)
	p, err := h.Services.Passkey.FinishSignIn(r.Context(), nonce, []byte(r.FormValue("passkey")))
	switch {
	case errors.Is(err, service.ErrPasskeyFailed):
		refuse("That passkey didn't work here. Try again, or sign in another way.")
		return
	case err != nil:
		status, msg := passkeyRefusal(err)
		if status == http.StatusInternalServerError {
			slog.Error("passkey sign-in", "error", err)
		}
		refuse(msg)
		return
	}

	user, token, err := h.passkeySession(r, p.UserID)
	if errors.Is(err, service.ErrAccountSuspended) {
		refuse(accountSuspendedMessage)
		return
	}
	if err != nil {
		slog.Error("passkey sign-in", "user_id", p.UserID, "error", err)
		refuse("Something went wrong. Please try again.")
		return
	}
	provider, err := h.Services.Passkey.SignInProvider(r.Context(), user.ID)
	if err != nil {
		slog.Error("passkey sign-in", "user_id", user.ID, "error", err)
		refuse("Something went wrong. Please try again.")
		return
	}
	if provider != "" {
		refuse("This account signs in with " + view.SSOProviderName(provider) + ". Sign in that way, then use your passkey if you are asked for a code.")
		return
	}
	if !h.loginAllowed(r, user) {
		refuse(loginDisabledMessage)
		return
	}
	h.startSession(w, r, user, token, next, map[string]any{"method": "passkey"})
}

func (h *Handler) passkeyOriginFor(r *http.Request, userID int64) string {
	usable, err := h.Services.Passkey.HasUsable(r.Context(), userID)
	if err != nil {
		slog.Error("load passkeys", "user_id", userID, "error", err)
	}
	if !usable {
		return ""
	}
	return h.Services.Passkey.Origin()
}

func (h *Handler) passkeyCheckOptions(w http.ResponseWriter, r *http.Request, purpose model.PasskeyPurpose, userID int64) {
	options, err := h.Services.Passkey.BeginCheck(r.Context(), purpose, userID)
	if err != nil {
		status, msg := passkeyRefusal(err)
		if status == http.StatusInternalServerError {
			slog.Error("passkey check options", "purpose", purpose, "user_id", userID, "error", err)
		}
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) PasskeySecondFactorOptions(w http.ResponseWriter, r *http.Request) {
	var pending string
	if c, err := r.Cookie(totpPendingCookieName); err == nil {
		pending = c.Value
	}
	userID, _, err := h.Services.TOTP.ParsePendingToken(pending, h.Cfg.Auth.JWTSecret)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "This sign-in has expired. Sign in again.")
		return
	}
	h.passkeyCheckOptions(w, r, model.PasskeySecondFactor, userID)
}

func (h *Handler) PasskeyConfirmOptions(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	h.passkeyCheckOptions(w, r, model.PasskeyConfirm, claims.UserID)
}

func (h *Handler) PasskeyResetOptions(w http.ResponseWriter, r *http.Request) {
	link, err := h.Services.PasswordReset.Check(r.Context(), r.FormValue("token"))
	if err != nil {
		slog.Error("check password reset link", "error", err)
		writeError(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	if link.State != model.PasswordResetPending {
		writeError(w, http.StatusForbidden, "This reset link no longer works. Reload the page.")
		return
	}
	h.passkeyCheckOptions(w, r, model.PasskeyPasswordReset, link.UserID)
}

func (h *Handler) passkeySession(r *http.Request, userID int64) (*model.User, string, error) {
	token, err := h.Services.User.GenerateTokenForUser(r.Context(), userID)
	if err != nil {
		return nil, "", err
	}
	user, err := h.Services.TOTP.StoreGetUser(r.Context(), userID)
	return user, token, err
}

// Order matters: Edge and Opera also say Chrome, Chrome also says Safari, and Android also says Linux.
var (
	browserTokens = [][2]string{{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}}
	systemTokens  = [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"}, {"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}}
)

func passkeyNameFor(userAgent string) string {
	find := func(tokens [][2]string) string {
		for _, t := range tokens {
			if strings.Contains(userAgent, t[0]) {
				return t[1]
			}
		}
		return ""
	}
	browser, system := find(browserTokens), find(systemTokens)
	switch {
	case browser != "" && system != "":
		return browser + " on " + system
	case browser+system != "":
		return browser + system
	}
	return "Passkey"
}

func (h *Handler) passkeysData(r *http.Request, userID int64) view.PasskeysData {
	svc := h.Services.Passkey
	d := view.PasskeysData{Off: !svc.Available(), Origin: svc.Origin()}
	keys, err := svc.List(r.Context(), userID)
	if err != nil {
		slog.Error("list passkeys", "user_id", userID, "error", err)
	}
	for _, k := range keys {
		d.Rows = append(d.Rows, view.PasskeyRow{Passkey: k, Usable: svc.Usable(k)})
	}
	if d.SignInProvider, err = svc.SignInProvider(r.Context(), userID); err != nil {
		slog.Error("load sign-in provider", "user_id", userID, "error", err)
	}
	return d
}
