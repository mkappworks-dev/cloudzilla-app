package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) confirmedSuperadmin(w http.ResponseWriter, r *http.Request) (middleware.Claims, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return claims, false
	}
	return claims, h.confirmAction(w, r, claims.UserID, confirmationFrom(r), "")
}

func (h *Handler) SetSCIMEnabled(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	on := r.FormValue("enabled") == "true"
	if err := h.Services.SCIM.SetEnabled(r.Context(), on); err != nil {
		scimAdminError(w, "switch", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSCIMSettings, model.AuditTargetInstance, 0, "", map[string]any{"enabled": on})
	redirectAfterSave(w, r, "/admin/sso#scim")
}

func (h *Handler) SaveSCIMSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	field := r.FormValue("nameid_field")
	if err := h.Services.SCIM.SetNameIDField(r.Context(), field, r.FormValue("superadmins_seen")); err != nil {
		scimAdminError(w, "settings", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSCIMSettings, model.AuditTargetInstance, 0, "", map[string]any{"nameid_field": field})
	redirectAfterSave(w, r, "/admin/sso#scim")
}

// The response is the only place the token is ever shown.
func (h *Handler) CreateSCIMToken(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	var expires *time.Time
	if v := r.FormValue("expires_days"); v != "" && v != "0" {
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 || days > 3650 {
			scimAdminError(w, "token create", service.ErrSCIMTokenInput)
			return
		}
		at := time.Now().AddDate(0, 0, days)
		expires = &at
	}
	raw, t, err := h.Services.SCIM.CreateToken(r.Context(), claims.UserID, r.FormValue("name"), expires)
	if err != nil {
		scimAdminError(w, "token create", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSCIMTokenCreate, model.AuditTargetSCIMToken, t.ID, t.Name, nil)
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" {
		tokens, err := h.Services.SCIM.ListTokens(r.Context())
		if err != nil {
			slog.Error("list scim tokens", "error", err)
			tokens = []model.SCIMToken{*t}
		}
		h.render(w, r, fragments.SCIMTokens(view.SCIMTokensFragData{Tokens: tokens, Created: raw}))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": raw, "name": t.Name, "expires_at": t.ExpiresAt})
}

func (h *Handler) DeleteSCIMToken(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "No such token.")
		return
	}
	name, err := h.Services.SCIM.DeleteToken(r.Context(), id)
	if err != nil {
		scimAdminError(w, "token delete", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSCIMTokenDelete, model.AuditTargetSCIMToken, id, name, nil)
	redirectAfterSave(w, r, "/admin/sso#scim")
}

// Synchronous, as for other instance-wide security settings; the change is already made, so a failed write is only logged.
func (h *Handler) auditSCIM(r *http.Request, c middleware.Claims, action, targetType string, targetID int64, targetName string, meta map[string]any) {
	if err := h.Services.AuditLog.RecordNow(r.Context(), r, c.UserID, c.Username, action, targetType, targetID, targetName, meta); err != nil {
		slog.Error("audit scim change", "action", action, "target_id", targetID, "error", err)
	}
}

func scimAdminError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, service.ErrSCIMNeedsSAML):
		writeError(w, http.StatusUnprocessableEntity, "Turn on SAML first: provisioned accounts sign in through it.")
	case errors.Is(err, service.ErrSCIMInvalidField):
		writeError(w, http.StatusUnprocessableEntity, "The NameID comes from userName or externalId.")
	case errors.Is(err, service.ErrSCIMSuperadminsChanged), errors.Is(err, service.ErrSCIMConflictChanged):
		writeError(w, http.StatusConflict, "This changed since the page was loaded. Reload it and look again.")
	case errors.Is(err, service.ErrSCIMNoAccount):
		writeError(w, http.StatusConflict, "No account is in the way. Change the user name at your identity provider.")
	case errors.Is(err, service.ErrSCIMLDAPAccount):
		writeError(w, http.StatusConflict, "That account signs in through LDAP, so it can't be linked.")
	case errors.Is(err, service.ErrSCIMAlreadyProvisioned):
		writeError(w, http.StatusConflict, "That account is already provisioned as someone else. Unlink it first.")
	case errors.Is(err, service.ErrSCIMSuperadminAlone):
		writeError(w, http.StatusConflict, "Link a superadmin's account on its own.")
	case errors.Is(err, service.ErrLastSuperadmin):
		writeError(w, http.StatusConflict, "The person is inactive at the identity provider, and this is the only active superadmin.")
	case errors.Is(err, service.ErrSCIMUserExists):
		writeError(w, http.StatusConflict, "Another account already has that userName or externalId.")
	case errors.Is(err, service.ErrEmailTaken):
		writeError(w, http.StatusConflict, "Another account has the email your identity provider sent, so nothing was linked.")
	case errors.Is(err, service.ErrSCIMNoNameID):
		writeError(w, http.StatusConflict, "Some provisioned accounts have no externalId, so nothing was changed. Map externalId at your identity provider first.")
	case errors.Is(err, service.ErrSCIMIdentityTaken):
		writeError(w, http.StatusConflict, "Another account already signs in with one of the new NameIDs, so nothing was changed.")
	case errors.Is(err, service.ErrTooManySCIMTokens):
		writeError(w, http.StatusConflict, "There are already two tokens. Delete one first.")
	case errors.Is(err, service.ErrSCIMTokenInput):
		writeError(w, http.StatusUnprocessableEntity, "Give the token a name of at most 100 characters.")
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "It's already gone. Reload the page.")
	default:
		slog.Error("scim settings", "op", op, "error", err)
		writeError(w, http.StatusInternalServerError, "Couldn't change the SCIM settings. Check the server logs.")
	}
}
