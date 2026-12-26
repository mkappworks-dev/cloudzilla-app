package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageLogin(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	if _, ok := middleware.ClaimsFromContext(r.Context()); ok {
		http.Redirect(w, r, safeNextPath(next), http.StatusSeeOther)
		return
	}
	data := h.loginData(r, next)
	if r.URL.Query().Get("reset") == "done" {
		data.Notice = passwordResetNotice
	}
	h.render(w, r, pages.Login(data))
}

func (h *Handler) loginData(r *http.Request, next string) view.LoginData {
	ldapEnabled, samlEnabled := h.ssoEnabled(r)
	return view.LoginData{
		BasePage:          basePage(r, h.Services),
		LDAPEnabled:       ldapEnabled,
		SAMLEnabled:       samlEnabled,
		GoogleConfigured:  h.googleConfigured(),
		AllowRegistration: h.Services.SiteSetting.AllowRegistration(r.Context()),
		PasskeyOrigin:     h.Services.Passkey.Origin(),
		Next:              next,
	}
}

func (h *Handler) renderLoginError(w http.ResponseWriter, r *http.Request, next, msg string) {
	data := h.loginData(r, next)
	data.Error = msg
	h.render(w, r, pages.Login(data))
}

func (h *Handler) loginAllowed(r *http.Request, user *model.User) bool {
	return service.LoginAllowed(user, h.Services.SiteSetting.AllowLogin(r.Context()))
}

func (h *Handler) PageLoginSubmit(w http.ResponseWriter, r *http.Request) {
	email := r.FormValue("email")
	password := r.FormValue("password")
	next := r.FormValue("next")
	renderLoginError := func(msg string) {
		data := h.loginData(r, next)
		data.Email, data.Error = email, msg
		h.render(w, r, pages.Login(data))
	}

	user, token, err := h.Services.User.Authenticate(r.Context(), email, password)
	if errors.Is(err, service.ErrAccountSuspended) {
		renderLoginError(accountSuspendedMessage)
		return
	}
	if err != nil {
		renderLoginError("Email or password is incorrect.")
		return
	}

	if !h.loginAllowed(r, user) {
		renderLoginError(loginDisabledMessage)
		return
	}

	if err := h.signIn(w, r, user, token, next); err != nil {
		renderLoginError("Internal error")
	}
}

// Shown only once the first factor has passed, so it doesn't tell a stranger the account exists.
const accountSuspendedMessage = "This account is suspended. Contact your administrator."

const loginDisabledMessage = "Login is currently disabled"

// Every web sign-in route ends here so none of them can skip TOTP.
func (h *Handler) signIn(w http.ResponseWriter, r *http.Request, user *model.User, token, next string) error {
	return h.signInLinking(w, r, user, token, next, nil)
}

func (h *Handler) signInLinking(w http.ResponseWriter, r *http.Request, user *model.User, token, next string, link *service.OAuthLink) error {
	totpEnabled, _, err := h.Services.TOTP.GetUserTOTPState(r.Context(), user.ID)
	if err != nil {
		return err
	}
	if !totpEnabled {
		if link != nil {
			if err := h.completeOAuthLink(r, *link); err != nil {
				return err
			}
		}
		h.startSession(w, r, user, token, next, nil)
		return nil
	}

	pendingToken, err := h.Services.TOTP.GeneratePendingToken(user.ID, h.Cfg.Auth.JWTSecret, link)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     totpPendingCookieName,
		Value:    pendingToken,
		HttpOnly: true,
		Secure:   h.Cfg.Auth.CookieSecure,
		Path:     "/",
		Expires:  time.Now().Add(5 * time.Minute),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, view.WithNext("/auth/2fa", next), http.StatusSeeOther)
	return nil
}

func (h *Handler) completeOAuthLink(r *http.Request, link service.OAuthLink) error {
	u, err := h.Services.OAuthLink.LinkByVerifiedEmail(r.Context(), link)
	if err != nil {
		return err
	}
	h.Services.AuditLog.Record(r.Context(), r, u.ID, u.Username, model.AuditActionOAuthConnect, model.AuditTargetUser, u.ID, u.Username,
		map[string]any{"provider": link.Provider, "oauth_id": link.ID, "email": link.Email, "via": "verified_email"})
	return nil
}

func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, user *model.User, token, next string, detail map[string]any) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.Cfg.Auth.CookieName,
		Value:    token,
		HttpOnly: true,
		Secure:   h.Cfg.Auth.CookieSecure,
		Path:     "/",
		Expires:  time.Now().Add(h.Cfg.Auth.JWTExpiry),
		SameSite: http.SameSiteLaxMode,
	})
	h.Services.AuditLog.Record(r.Context(), r, user.ID, user.Username, model.AuditActionLogin, "user", user.ID, user.Username, detail)
	http.Redirect(w, r, safeNextPath(next), http.StatusSeeOther)
}

// Rejects schemed, protocol-relative and non-rooted URLs to prevent open redirects. Browsers read "/\host" as "//host" and
// strip tabs and newlines before parsing, so both are refused too. A backslash anywhere in the path is refused because
// http.Redirect cleans the path, turning "/./\host" into "/\host".
func safeNextPath(next string) string {
	nextPath, _, _ := strings.Cut(next, "?")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsRune(nextPath, '\\') ||
		strings.ContainsFunc(next, unicode.IsControl) {
		return "/"
	}
	return next
}
