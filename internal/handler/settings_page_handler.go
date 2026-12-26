package handler

import (
	"context"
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

const (
	backupCodesCookieName = "cz_backup_codes"
	newTokenCookieName    = "cz_new_token"
)

// A cookie keeps the one-time secret out of URLs, browser history, proxy logs and Referer.
func (h *Handler) setSettingsFlash(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/settings", MaxAge: 300,
		HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) takeSettingsFlash(w http.ResponseWriter, r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || c.Value == "" {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: "/settings", MaxAge: -1,
		HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	return c.Value
}

// quotaSummary is "" when no quota applies or its usage can't be read: the line is a courtesy, not worth failing the page.
func (h *Handler) quotaSummary(ctx context.Context, o service.QuotaOwner) string {
	u, err := h.Services.Quota.Usage(ctx, o)
	if err != nil {
		slog.Warn("read quota usage", "user_id", o.UserID, "org_id", o.OrgID, "error", err)
		return ""
	}
	return u.Summary()
}

func (h *Handler) packageUsage(ctx context.Context, o service.QuotaOwner) string {
	s, err := h.Services.Package.UsageSummary(ctx, o)
	if err != nil {
		slog.Warn("read package usage", "user_id", o.UserID, "org_id", o.OrgID, "error", err)
		return ""
	}
	return s
}

func (h *Handler) hasPackages(ctx context.Context, userID int64) bool {
	used, err := h.Services.Package.Usage(ctx, service.QuotaOwner{UserID: userID})
	if err != nil {
		slog.Warn("read package usage", "user_id", userID, "error", err)
	}
	return used > 0
}

func (h *Handler) PageSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	ctx := r.Context()

	user, err := h.Services.User.GetByID(ctx, claims.UserID)
	if err != nil {
		h.ServerError(w, r)
		return
	}

	keys, _ := h.Services.SSHKey.ListByUser(ctx, claims.UserID)
	if keys == nil {
		keys = []model.SSHKey{}
	}
	tokens, _ := h.Services.AccessToken.List(ctx, claims.UserID)
	replies, _ := h.Services.SavedReply.List(ctx, claims.UserID)
	apps, _ := h.Services.OAuthApp.ListByOwner(ctx, claims.UserID)
	auths, _ := h.Services.OAuthApp.ListAuthorizationsByUser(ctx, claims.UserID)

	enabled, secret, _ := h.Services.TOTP.GetUserTOTPState(ctx, claims.UserID)
	data := view.SettingsData{
		BasePage:            basePage(r, h.Services),
		User:                *user,
		SSHKeys:             keys,
		Tokens:              tokens,
		SavedReplies:        replies,
		OAuthApps:           apps,
		OAuthAuthorizations: auths,
		TOTPEnabled:         enabled,
		NewToken:            h.takeSettingsFlash(w, r, newTokenCookieName),
		NoreplyEmail:        h.Services.User.NoreplyEmail(ctx, user),
		GoogleConfigured:    h.googleConfigured(),
		GoogleConnected:     user.OAuthProvider == googleProvider,
		HasPassword:         user.PasswordHash != "",
		Confirm:             h.confirmFactors(r, claims.UserID),
		Passkeys:            h.passkeysData(r, claims.UserID),

		ConnectedAccountsNotice: h.takeSettingsFlash(w, r, settingsNoticeCookieName),
	}
	data.OwnerContext = user.Username
	data.Profile = h.profileHeader(ctx, user, &claims.UserID)
	data.Profile.Active = "settings"
	if repos, err := h.Services.Repo.ListByOwnerVisibleTo(ctx, user.Username, &claims.UserID); err != nil {
		slog.Warn("settings: failed to count repositories", "user_id", claims.UserID, "error", err)
	} else {
		data.Profile.ReposTotal = len(repos)
	}
	data.QuotaSummary = h.quotaSummary(ctx, service.QuotaOwner{UserID: claims.UserID})
	data.UsernameHold = h.Services.User.UsernameHold()
	data.HasPackages = h.hasPackages(ctx, claims.UserID)
	if data.FormerNames, err = h.Services.User.FormerNames(ctx, claims.UserID); err != nil {
		slog.Error("list former usernames", "user_id", claims.UserID, "error", err)
	}
	data.PackageUsage = h.packageUsage(ctx, service.QuotaOwner{UserID: claims.UserID})
	data.EmailVerificationAvailable = h.Services.EmailVerifier.Available()
	if data.EmailVerificationAvailable && !user.EmailVerified() {
		if data.VerificationLinkSent, err = h.Services.EmailVerifier.LinkPending(ctx, claims.UserID); err != nil {
			slog.Error("check pending verification link", "user_id", claims.UserID, "error", err)
		}
	}
	if data.AdditionalEmails, err = h.Services.EmailVerifier.Addresses(ctx, claims.UserID); err != nil {
		slog.Error("list additional emails", "user_id", claims.UserID, "error", err)
	}
	if data.SigningKeys, err = h.signingKeysFragData(ctx, claims.UserID); err != nil {
		slog.Error("list signing keys", "user_id", claims.UserID, "error", err)
	}
	if data.Export, err = h.Services.Export.Latest(ctx, claims.UserID); err != nil {
		slog.Error("load latest export", "user_id", claims.UserID, "error", err)
	}
	if data.Imported, err = h.Services.ImportedAuthor.Contributions(ctx, claims.UserID); err != nil {
		slog.Error("list imported contributions", "user_id", claims.UserID, "error", err)
	}
	data.ExportEmails = h.Services.Email.Enabled()
	if !enabled && secret.Valid && secret.String != "" {
		data.TOTPPendingSecret = secret.String
		if data.TOTPQRCode, err = h.Services.TOTP.EnrolmentQRCode(ctx, claims.Username, "Cloudzilla", secret.String); err != nil {
			slog.Error("render totp qr code", "user_id", claims.UserID, "error", err)
		}
	}

	if codes := h.takeSettingsFlash(w, r, backupCodesCookieName); codes != "" {
		data.BackupCodes = strings.Split(codes, ",")
	}
	if data.NewToken != "" || len(data.BackupCodes) > 0 {
		w.Header().Set("Cache-Control", "no-store")
	}

	data.SessionsRevoked = r.URL.Query().Get("sessions_revoked") == "1"
	data.PasswordChanged = r.URL.Query().Get("password_changed") == "1"
	data.PasswordError = r.URL.Query().Get("password_error")
	if r.URL.Query().Get("profile_saved") == "1" {
		data.ProfileSaved = true
	}
	if e := r.URL.Query().Get("profile_error"); strings.HasPrefix(e, "google_") {
		data.ConnectedAccountsError = e
	} else if e != "" {
		data.ProfileError = e
	}

	h.render(w, withKnownAvatars(r, map[string]string{user.Username: user.AvatarKey}), pages.Settings(data))
}

func (h *Handler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	refuse := func(code string) { refuseSettingsForm(w, r, profileFormError, "profile", code) }
	before, err := h.Services.User.GetByID(r.Context(), claims.UserID)
	if err != nil {
		refuse("update_failed")
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	err = h.Services.User.UpdateProfile(
		r.Context(),
		claims.UserID,
		r.FormValue("name"),
		email,
		r.FormValue("bio"),
		r.FormValue("company"),
		r.FormValue("location"),
		confirmationFrom(r),
	)
	if _, code, refused := reauthRefusal(claims.UserID, err); refused {
		refuse(code)
		return
	}
	if err != nil {
		switch err {
		case service.ErrInvalidEmail:
			refuse("invalid_email")
		case service.ErrEmailTaken:
			refuse("email_taken")
		default:
			refuse("update_failed")
		}
		return
	}
	if before.Email != email {
		h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionEmailChange, model.AuditTargetUser, claims.UserID, claims.Username,
			map[string]any{"from": before.Email, "to": email})
	}
	redirectAfterSave(w, r, "/settings?profile_saved=1#profile")
}

const profileFormError = "#profile-form-error"

// The change ends every session, so this browser gets a new one.
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	refuse := func(code string) {
		http.Redirect(w, r, "/settings?password_error="+code+"#password", http.StatusSeeOther)
	}
	newPassword := r.FormValue("new_password")
	if newPassword != r.FormValue("new_password_confirm") {
		refuse("password_mismatch")
		return
	}
	token, err := h.Services.User.ChangePassword(r.Context(), claims.UserID, confirmationFrom(r), newPassword)
	if err != nil {
		code := "password_change_failed"
		switch {
		case errors.Is(err, service.ErrPasswordTooShort):
			code = "password_too_short"
		case errors.Is(err, service.ErrPasswordTooLong):
			code = "password_too_long"
		default:
			if _, c, refused := reauthRefusal(claims.UserID, err); refused {
				code = c
			} else {
				slog.Error("change password", "user_id", claims.UserID, "error", err)
			}
		}
		refuse(code)
		return
	}
	h.setAuthCookie(w, token)
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionPasswordChange, model.AuditTargetUser, claims.UserID, claims.Username, nil)
	http.Redirect(w, r, "/settings?password_changed=1#password", http.StatusSeeOther)
}

func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(r.FormValue("confirm_username")) != claims.Username {
		http.Redirect(w, r, "/settings?profile_error=delete_confirm_mismatch#delete", http.StatusSeeOther)
		return
	}
	if _, err := h.Services.Reauth.Confirm(r.Context(), claims.UserID, confirmationFrom(r)); err != nil {
		redirectReauthRefusal(w, r, claims.UserID, err, "", "delete")
		return
	}
	if err := h.Services.User.DeleteUser(r.Context(), claims.UserID); err != nil {
		code := "delete_failed"
		switch {
		case errors.Is(err, service.ErrSoleOrgOwner):
			code = "sole_org_owner"
		case errors.Is(err, service.ErrLastSuperadmin):
			code = "last_superadmin"
		default:
			slog.Error("delete account failed", "user_id", claims.UserID, "error", err)
		}
		http.Redirect(w, r, "/settings?profile_error="+code+"#delete", http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: h.Cfg.Auth.CookieName, Value: "", MaxAge: -1, Path: "/", HttpOnly: true, Secure: h.Cfg.Auth.CookieSecure,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) PageNotifications(w http.ResponseWriter, r *http.Request) {
	if redirectNotificationForm(w, r) {
		return
	}
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	data, r, err := h.notificationsData(r, claims.UserID)
	if err != nil {
		slog.Error("notifications page: list failed", "user_id", claims.UserID, "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.Notifications(data))
}
