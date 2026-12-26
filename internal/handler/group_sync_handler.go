package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const syncedMemberMessage = "This membership comes from a group at the identity provider. Remove the person from the group there."

func (h *Handler) SaveGroupSyncSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	set := model.GroupSyncSettings{Source: r.FormValue("source"), Attribute: r.FormValue("attribute")}
	if err := h.Services.GroupSync.SaveSettings(r.Context(), set); err != nil {
		groupSyncError(w, "settings", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSSOGroupSettings, model.AuditTargetInstance, 0, "", map[string]any{"source": set.Source, "attribute": set.Attribute})
	redirectAfterSave(w, r, "/admin/sso#groups")
}

func (h *Handler) AddGroupMapping(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	m, err := h.Services.GroupSync.AddMapping(r.Context(), r.FormValue("source"), r.FormValue("group"), r.FormValue("target"))
	if err != nil {
		groupSyncError(w, "mapping add", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSSOMappingAdd, model.AuditTargetOrg, m.OrgID, m.OrgName, mappingMeta(m))
	redirectAfterSave(w, r, "/admin/sso#groups")
}

func (h *Handler) DeleteGroupMapping(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.confirmedSuperadmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		groupSyncError(w, "mapping delete", sql.ErrNoRows)
		return
	}
	m, err := h.Services.GroupSync.DeleteMapping(r.Context(), id)
	if err != nil {
		groupSyncError(w, "mapping delete", err)
		return
	}
	h.auditSCIM(r, claims, model.AuditActionAdminSSOMappingDelete, model.AuditTargetOrg, m.OrgID, m.OrgName, mappingMeta(m))
	redirectAfterSave(w, r, "/admin/sso#groups")
}

func mappingMeta(m *model.GroupMapping) map[string]any {
	meta := map[string]any{"group": m.Group.Name, "source": m.Group.Source}
	if m.TeamID != nil {
		meta["team"] = m.TeamSlug
	}
	return meta
}

func groupSyncError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, service.ErrGroupSource):
		writeError(w, http.StatusUnprocessableEntity, "Groups come from SAML, from SCIM or from nowhere.")
	case errors.Is(err, service.ErrGroupAttribute):
		writeError(w, http.StatusUnprocessableEntity, "Enter the SAML attribute that lists a person's groups.")
	case errors.Is(err, service.ErrGroupValueMissing):
		writeError(w, http.StatusUnprocessableEntity, "Choose or enter a group.")
	case errors.Is(err, service.ErrMappingTarget):
		writeError(w, http.StatusUnprocessableEntity, "No organization or team has that name. Enter org or org/team.")
	case errors.Is(err, service.ErrGroupUnknown):
		writeError(w, http.StatusUnprocessableEntity, "The identity provider hasn't sent that group.")
	case errors.Is(err, service.ErrMappingExists):
		writeError(w, http.StatusConflict, "That group is already mapped there.")
	case errors.Is(err, service.ErrGroupSyncOff):
		writeError(w, http.StatusConflict, "The source of groups changed since the page was loaded. Reload it.")
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "It's already gone. Reload the page.")
	default:
		slog.Error("group mapping", "op", op, "error", err)
		writeError(w, http.StatusInternalServerError, "Couldn't change the group mapping. Check the server logs.")
	}
}
