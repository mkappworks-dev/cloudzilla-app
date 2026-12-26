package handler

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// LinkSCIMConflicts takes conflict=<id>:<seen> once per account, and revoke=<id> for those whose keys and tokens go too.
func (h *Handler) LinkSCIMConflicts(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	var links []service.SCIMLink
	for _, v := range r.Form["conflict"] {
		id, seen, _ := strings.Cut(v, ":")
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || slices.ContainsFunc(links, func(l service.SCIMLink) bool { return l.ConflictID == n }) {
			scimAdminError(w, "link", service.ErrSCIMConflictChanged)
			return
		}
		links = append(links, service.SCIMLink{ConflictID: n, Seen: seen, Revoke: slices.Contains(r.Form["revoke"], id)})
	}
	linked, err := h.Services.SCIM.Link(r.Context(), links)
	if err != nil {
		scimAdminError(w, "link", err)
		return
	}
	for _, l := range linked {
		c := l.Conflict
		meta := map[string]any{"user_name": c.UserName, "external_id": c.ExternalID}
		if !c.IsSuperadmin && !strings.EqualFold(c.AccountEmail, c.Email) {
			meta["old_email"], meta["email"] = c.AccountEmail, c.Email
		}
		if l.Revoked != nil {
			meta["revoked"] = revokedMeta(*l.Revoked)
		}
		h.auditSCIM(r, claims, model.AuditActionAdminSCIMLink, model.AuditTargetUser, *c.UserID, c.Username, meta)
	}
	redirectAfterSave(w, r, "/admin/sso#scim")
}

func (h *Handler) ApproveSCIMConflict(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		scimAdminError(w, "approve", service.ErrSCIMConflictChanged)
		return
	}
	old, c, err := h.Services.SCIM.Approve(r.Context(), id, r.FormValue("seen"))
	if err != nil {
		scimAdminError(w, "approve", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSCIMApprove, model.AuditTargetUser, old.UserID, old.Username, map[string]any{
		"old_user_name": old.UserName, "user_name": c.UserName, "old_external_id": old.ExternalID, "external_id": c.ExternalID,
	})
	redirectAfterSave(w, r, "/admin/sso#scim")
}

func (h *Handler) RenameSCIMConflict(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		scimAdminError(w, "rename", service.ErrSCIMConflictChanged)
		return
	}
	u, c, err := h.Services.SCIM.RenameConflict(r.Context(), id, r.FormValue("seen"), strings.TrimSpace(r.FormValue("username")))
	// The account is renamed once u is set, whatever failed afterwards.
	if u != nil {
		h.auditSCIM(r, claims, model.AuditActionAdminSCIMRename, model.AuditTargetUser, u.ID, u.Username, map[string]any{"from": c.Username, "to": u.Username})
	}
	if err != nil {
		if status, msg := userRenameError(err); status != http.StatusInternalServerError {
			writeError(w, status, msg)
			return
		}
		scimAdminError(w, "rename", err)
		return
	}
	redirectAfterSave(w, r, "/admin/sso#scim")
}
