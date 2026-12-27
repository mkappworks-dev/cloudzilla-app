package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) adminUserAction(w http.ResponseWriter, r *http.Request, action string, do func(claims middleware.Claims, username string) (*model.User, map[string]any, error)) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), "") {
		return
	}
	username := chi.URLParam(r, "username")
	u, meta, err := do(claims, username)
	if err != nil {
		status, msg := adminUserActionError(err)
		if status == http.StatusInternalServerError {
			slog.Error("admin user action", "action", action, "username", username, "error", err)
		}
		writeError(w, status, msg)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, action, model.AuditTargetUser, u.ID, u.Username, meta)
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/admin/users/"+u.Username, http.StatusSeeOther)
}

func adminUserActionError(err error) (int, string) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound, "No such user."
	case errors.Is(err, service.ErrAdminSelf):
		return http.StatusForbidden, "Change your own account under Account settings."
	case errors.Is(err, service.ErrLastSuperadmin):
		return http.StatusConflict, "This is the only active superadmin. Make another account a superadmin first."
	case errors.Is(err, service.ErrUserSuspended):
		return http.StatusConflict, "Unsuspend the account first."
	case errors.Is(err, service.ErrSoleOrgOwner):
		return http.StatusConflict, "This account is the only owner of an organization. Add another owner or delete the organization first."
	case errors.Is(err, service.ErrPasswordResetNoPassword):
		return http.StatusConflict, "This account signs in with Google or single sign-on, so it has no password to reset."
	case errors.Is(err, service.ErrNotSAMLLinked):
		return http.StatusConflict, "This account isn't linked to SAML."
	case errors.Is(err, service.ErrPasskeyNotFound):
		return http.StatusConflict, "This account has no passkeys."
	case errors.Is(err, service.ErrDeleteConfirmMismatch):
		return http.StatusBadRequest, "Type the username to confirm."
	}
	return http.StatusInternalServerError, "Couldn't change the account. Please try again."
}

const (
	maxSuspendReason         = 500
	adminUserDeleteFormError = "#admin-user-delete-error"
)

func (h *Handler) AdminSuspendUser(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserSuspend, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		reason := strings.TrimSpace(r.FormValue("reason"))
		if len(reason) > maxSuspendReason {
			reason = reason[:maxSuspendReason]
		}
		u, err := h.Services.AdminUser.Suspend(r.Context(), c.UserID, username)
		return u, map[string]any{"reason": reason}, err
	})
}

func (h *Handler) AdminUnlinkUser(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminSCIMUnlink, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, nameID, err := h.Services.AdminUser.Unlink(r.Context(), c.UserID, username)
		return u, map[string]any{"name_id": nameID}, err
	})
}

func (h *Handler) AdminUnsuspendUser(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserUnsuspend, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, err := h.Services.AdminUser.Unsuspend(r.Context(), c.UserID, username)
		return u, nil, err
	})
}

func (h *Handler) AdminPromoteUser(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserPromote, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, err := h.Services.AdminUser.Promote(r.Context(), c.UserID, username)
		return u, nil, err
	})
}

func (h *Handler) AdminDemoteUser(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserDemote, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, err := h.Services.AdminUser.Demote(r.Context(), c.UserID, username)
		return u, nil, err
	})
}

func (h *Handler) AdminResetUserTOTP(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUser2FAReset, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, err := h.Services.AdminUser.ResetTOTP(r.Context(), c.UserID, username)
		return u, nil, err
	})
}

func (h *Handler) AdminRemoveUserPasskeys(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserPasskeysRemove, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, n, err := h.Services.AdminUser.RemovePasskeys(r.Context(), c.UserID, username)
		return u, map[string]any{"passkeys": n}, err
	})
}

func (h *Handler) AdminRevokeUserCredentials(w http.ResponseWriter, r *http.Request) {
	h.adminUserAction(w, r, model.AuditActionAdminUserCredentialsRevoke, func(c middleware.Claims, username string) (*model.User, map[string]any, error) {
		u, n, err := h.Services.AdminUser.RevokeCredentials(r.Context(), c.UserID, username)
		return u, revokedMeta(n), err
	})
}

func revokedMeta(n model.RevokedCredentials) map[string]any {
	return map[string]any{"access_tokens": n.AccessTokens, "ssh_keys": n.SSHKeys, "gpg_keys": n.GPGKeys, "ssh_signing_keys": n.SSHSigningKeys, "oauth_authorizations": n.OAuthAuthorizations, "passkeys": n.Passkeys}
}

// Answers with the link instead of reloading the page, since this response is the only place it is ever shown.
func (h *Handler) AdminIssuePasswordResetLink(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), "") {
		return
	}
	username := chi.URLParam(r, "username")
	// Taken before issuing, so the shown expiry is never later than the stored one.
	expiresAt := time.Now().Add(service.PasswordResetManualTTL)
	u, link, err := h.Services.AdminUser.IssuePasswordResetLink(r.Context(), claims.UserID, username)
	if err != nil {
		status, msg := adminUserActionError(err)
		if status == http.StatusInternalServerError {
			slog.Error("admin issue password reset link", "username", username, "error", err)
		}
		writeError(w, status, msg)
		return
	}
	// A link that isn't in the audit log is never shown.
	if err := h.Services.AuditLog.RecordNow(r.Context(), r, claims.UserID, claims.Username, model.AuditActionPasswordResetLink,
		model.AuditTargetUser, u.ID, u.Username, map[string]any{"issued_by": model.PasswordResetByAdmin}); err != nil {
		slog.Error("admin issue password reset link: audit", "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "Couldn't record the link, so it wasn't shown. Please try again.")
		return
	}
	h.Services.AdminUser.NotifyPasswordResetLink(u.ID)
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") != "true" {
		writeJSON(w, http.StatusOK, map[string]any{"link": link, "expires_at": expiresAt.UTC().Format(time.RFC3339)})
		return
	}
	h.render(w, r, fragments.AdminResetLink(view.AdminResetLinkFragData{
		Username:  u.Username,
		Link:      link,
		ExpiresAt: expiresAt,
		Notified:  h.Services.Email.Enabled(),
	}))
}

const adminOrgOwnerFormError = "#admin-org-owner-error"

func (h *Handler) AdminAddOrgOwner(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	// The account page posts from an inline form with no slot; the organization list posts from a dialog.
	list := adminReturn(r, "")
	slot := ""
	if list != "" {
		slot = adminOrgOwnerFormError
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), slot) {
		return
	}
	orgName := chi.URLParam(r, "org")
	username := strings.TrimSpace(r.FormValue("username"))
	org, u, err := h.Services.Org.AdminAddOwner(r.Context(), orgName, username)
	if err != nil {
		status, msg := adminUserActionError(err)
		if status == http.StatusInternalServerError {
			slog.Error("admin add org owner", "org", orgName, "username", username, "error", err)
		}
		if slot != "" && r.Header.Get("HX-Request") == "true" {
			renderFormRefusal(w, r, status, slot, msg)
			return
		}
		writeError(w, status, msg)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionAdminOrgOwnerAdd, model.AuditTargetOrg, org.ID, org.Name,
		map[string]any{"username": u.Username})
	if list != "" {
		redirectAfterAction(w, r, list)
		return
	}
	account := u.Username
	if from := strings.TrimSpace(r.FormValue("from")); from != "" {
		account = from
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/admin/users/"+url.PathEscape(account), http.StatusSeeOther)
}

func (h *Handler) AdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	username := chi.URLParam(r, "username")
	// Checked before the password so a typo doesn't spend a confirmation attempt.
	if strings.TrimSpace(r.FormValue("confirm_username")) != username {
		writeError(w, http.StatusBadRequest, "Type the username to confirm.")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), adminUserDeleteFormError) {
		return
	}
	u, err := h.Services.AdminUser.Delete(r.Context(), claims.UserID, username, r.FormValue("confirm_username"))
	if err != nil {
		status, msg := adminUserActionError(err)
		if status == http.StatusInternalServerError {
			slog.Error("admin delete user", "username", username, "error", err)
		}
		writeError(w, status, msg)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionAdminUserDelete, model.AuditTargetUser, u.ID, u.Username,
		map[string]any{"email": u.Email})
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/admin/users")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (h *Handler) AdminCreateUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	htmx := r.Header.Get("HX-Request") == "true"
	slot := ""
	if htmx {
		slot = fragments.AdminNewUserErrorSlot
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), slot) {
		return
	}
	form := view.AdminNewUserFormData{
		Username: strings.TrimSpace(r.FormValue("username")),
		Email:    strings.TrimSpace(r.FormValue("email")),
		Name:     strings.TrimSpace(r.FormValue("name")),
	}
	refuse := func(status int, msg string) {
		if htmx {
			h.render(w, r, fragments.AdminNewUserForm(form))
			return
		}
		writeError(w, status, msg)
	}

	u, link, err := h.Services.AdminUser.CreateUser(r.Context(), form.Username, form.Email, form.Name)
	switch {
	case errors.Is(err, service.ErrInvalidOwnerName):
		form.UsernameError = "Use 1-39 letters, digits, - or _, starting with a letter or digit, and not a reserved name."
		refuse(http.StatusBadRequest, form.UsernameError)
		return
	case errors.Is(err, service.ErrUsernameTaken):
		form.UsernameError = "This username is already taken."
		refuse(http.StatusConflict, form.UsernameError)
		return
	case errors.Is(err, service.ErrInvalidEmail):
		form.EmailError = "Enter a valid email address."
		refuse(http.StatusBadRequest, form.EmailError)
		return
	case errors.Is(err, service.ErrEmailTaken):
		form.EmailError = "This address already has an account."
		refuse(http.StatusConflict, form.EmailError)
		return
	case err != nil && u == nil:
		slog.Error("admin create user", "username", form.Username, "error", err)
		form.Error = "Couldn't create the account. Please try again."
		refuse(http.StatusInternalServerError, form.Error)
		return
	}

	auditErr := h.Services.AuditLog.RecordNow(r.Context(), r, claims.UserID, claims.Username, model.AuditActionAdminUserCreate,
		model.AuditTargetUser, u.ID, u.Username, map[string]any{"email": u.Email})
	if err != nil || auditErr != nil {
		slog.Error("admin create user: link", "username", u.Username, "error", err, "audit_error", auditErr)
		// A link that isn't in the audit log is never shown.
		form.Error = "@" + u.Username + " was created, but its set-password link couldn't be shown. Issue one from the account's page."
		refuse(http.StatusInternalServerError, form.Error)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !htmx {
		writeJSON(w, http.StatusCreated, map[string]any{
			"username":   u.Username,
			"link":       link,
			"expires_at": time.Now().Add(service.PasswordResetManualTTL).UTC().Format(time.RFC3339),
		})
		return
	}
	h.render(w, r, fragments.AdminUserCreated(view.AdminUserCreatedData{Username: u.Username, Link: link}))
}

func (h *Handler) AdminRenameUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), usernameFormError) {
		return
	}
	old := chi.URLParam(r, "username")
	u, err := h.Services.AdminUser.Rename(r.Context(), claims.UserID, old, r.FormValue("new_username"))
	if err != nil {
		h.refuseUserRename(w, r, err, usernameFormError)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionAdminUserRename, model.AuditTargetUser, u.ID, u.Username,
		map[string]any{"from": old, "to": u.Username})
	redirectAfterSave(w, r, "/admin/users/"+url.PathEscape(u.Username))
}

func (h *Handler) AdminReleaseUsername(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), formerNamesFormError) {
		return
	}
	name := chi.URLParam(r, "name")
	holderID, err := h.Services.AdminUser.ReleaseName(r.Context(), name)
	if err != nil {
		h.refuseUserRename(w, r, err, formerNamesFormError)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionAdminNameRelease, model.AuditTargetUser, holderID, name,
		map[string]any{"name": name})
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}
