package handler

import (
	"encoding/json"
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
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

type createOrgRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
}

type addOrgMemberRequest struct {
	Username  string `json:"username"`
	Role      string `json:"role"`
	Password  string `json:"password"`
	Code      string `json:"code"`
	EmailCode string `json:"email_code"`
	Team      string `json:"team"` // optional team slug to add the new member to
}

const (
	inviteMemberFormError = "#invite-member-form-error"
	transferOrgFormError  = "#transfer-org-form-error"
	deleteOrgFormError    = "#delete-org-form-error"
)

// orgPromoteFormError is the error slot of the dialog that makes userID an owner.
func orgPromoteFormError(userID int64) string {
	return "#org-promote-error-" + strconv.FormatInt(userID, 10)
}

// confirmOwnerGrant confirms an action that makes someone an owner of orgID:
// owners get every repository in the org, members none until added to one. It
// checks the caller is an owner first, so only an owner's attempt is counted.
func (h *Handler) confirmOwnerGrant(w http.ResponseWriter, r *http.Request, orgID, userID int64, c service.Confirmation, slot string) bool {
	if !h.Services.Org.IsOwner(r.Context(), orgID, userID) {
		writeError(w, http.StatusForbidden, "only org owners can do this")
		return false
	}
	return h.confirmGrant(w, r, userID, c, slot)
}

type createOrgRepoRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Private     *bool  `json:"private"` // nil: use the org's default visibility
	AddReadme   bool   `json:"add_readme"`
	Gitignore   string `json:"gitignore"`
	License     string `json:"license"`
}

func (h *Handler) CreateOrg(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createOrgRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	org, err := h.Services.Org.Create(r.Context(), claims.UserID, req.Name, req.DisplayName, req.Description)
	if errors.Is(err, service.ErrInvalidOrgName) {
		writeError(w, http.StatusUnprocessableEntity, invalidOrgNameMessage)
		return
	}
	if errors.Is(err, service.ErrOrgNameTaken) {
		writeError(w, http.StatusUnprocessableEntity, "That name is already taken")
		return
	}
	if err != nil {
		slog.Error("failed to create org", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create organization")
		return
	}
	writeJSON(w, http.StatusCreated, org)
}

func (h *Handler) GetOrg(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}
	org.AvatarURL = apiAvatarURL(h.Cfg.Server.BaseURL, org.AvatarKey, org.AvatarURL)
	writeJSON(w, http.StatusOK, org)
}

func (h *Handler) ListOrgMembers(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}
	members, err := h.Services.Org.ListMembers(r.Context(), org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list members")
		return
	}
	if members == nil {
		members = []model.OrgMember{}
	}
	writeJSON(w, http.StatusOK, members)
}

func (h *Handler) AddOrgMember(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req addOrgMemberRequest
	if err := r.ParseForm(); err == nil && r.FormValue("username") != "" {
		req.Username = r.FormValue("username")
		req.Role = r.FormValue("role")
		req.Password = r.FormValue("password")
		req.Code = r.FormValue("code")
		req.EmailCode = r.FormValue("email_code")
		req.Team = r.FormValue("team")
	} else {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if req.Role == "" {
		req.Role = string(model.OrgRoleMember)
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	htmx := r.Header.Get("HX-Request") == "true"
	targetUser, err := h.Services.User.GetByUsername(r.Context(), req.Username)
	if err != nil {
		if htmx {
			renderFormError(w, inviteMemberFormError, "No user has that username.")
			return
		}
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if model.OrgRole(req.Role) == model.OrgRoleOwner &&
		!h.confirmOwnerGrant(w, r, org.ID, claims.UserID, service.Confirmation{Password: req.Password, Code: req.Code, OneTimeCode: req.EmailCode}, inviteMemberFormError) {
		return
	}

	if req.Team != "" {
		if _, err := h.Services.Team.Get(r.Context(), org.ID, claims.UserID, req.Team); err != nil {
			if htmx {
				renderFormError(w, inviteMemberFormError, "No team has that name.")
				return
			}
			writeError(w, http.StatusUnprocessableEntity, "team not found")
			return
		}
	}

	if err := h.Services.Org.AddMember(r.Context(), org.ID, claims.UserID, targetUser.ID, model.OrgRole(req.Role)); err != nil {
		if htmx {
			renderFormError(w, inviteMemberFormError, err.Error())
			return
		}
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if req.Team != "" {
		if _, err := h.Services.Team.AddMember(r.Context(), org.ID, claims.UserID, req.Team, targetUser.ID); err != nil {
			slog.Error("org members: add to team", "org", org.Name, "team", req.Team, "error", err)
			if htmx {
				renderFormError(w, inviteMemberFormError, "Added @"+targetUser.Username+" to "+org.Name+", but not to the team. Add them from the team page.")
				return
			}
			writeError(w, http.StatusInternalServerError, "member added, team add failed")
			return
		}
	}

	if htmx {
		h.renderOrgMemberList(w, r, org, claims.UserID, h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

const memberCandidateLimit = 8

// OrgMemberCandidates fills the Add member dialog's handle suggestions with people not yet in the org.
func (h *Handler) OrgMemberCandidates(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	org, err := h.Services.Org.Get(r.Context(), chi.URLParam(r, "org"))
	if err != nil || !h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID) {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}
	members, err := h.Services.Org.ListMembers(r.Context(), org.ID)
	if err != nil {
		h.ServerError(w, r)
		return
	}
	// Ask for more than we show: members are dropped after the lookup.
	users, err := h.Services.Search.SuggestUsernames(r.Context(), r.FormValue("username"), memberCandidateLimit+len(members))
	if err != nil {
		slog.Warn("org member candidates", "org", org.Name, "error", err)
	}
	inOrg := make(map[int64]bool, len(members))
	for _, m := range members {
		inOrg[m.UserID] = true
	}
	names := make([]string, 0, memberCandidateLimit)
	for _, u := range users {
		if !inOrg[u.ID] && len(names) < memberCandidateLimit {
			names = append(names, u.Username)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	h.render(w, r, fragments.UsernameOptions(names))
}

// renderOrgMemberList answers a member change with the list that sent it: the People tab's, filtered as it was
// (view=people, q, filter_role), or the settings card's.
func (h *Handler) renderOrgMemberList(w http.ResponseWriter, r *http.Request, org *model.Organization, viewerID int64, canManage bool) {
	data := view.OrgMembersFragData{OrgName: org.Name, CanManage: canManage, ViewerID: viewerID}
	members, err := h.Services.Org.ListMembers(r.Context(), org.ID)
	if err == nil && r.FormValue("view") == "people" {
		data.People, data.Swap = true, true
		data.Query = strings.TrimSpace(r.FormValue("q"))
		if data.RoleFilter = model.OrgRole(r.FormValue("filter_role")); !data.RoleFilter.Valid() {
			data.RoleFilter = ""
		}
		data.Total = len(members)
		if data.Filtered() {
			members, err = h.Services.Org.SearchMembers(r.Context(), org.ID, data.Query, data.RoleFilter)
		}
	}
	if err != nil {
		slog.Error("org members: list", "org", org.Name, "error", err)
		h.ServerError(w, r)
		return
	}
	if members == nil {
		members = []model.OrgMember{}
	}
	data.Members = members
	h.render(w, h.withAvatars(r, memberNames(members)...), fragments.OrgMembers(data))
}

func (h *Handler) RemoveOrgMember(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	targetUsername := chi.URLParam(r, "username")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	targetUser, err := h.Services.User.GetByUsername(r.Context(), targetUsername)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	if err := h.Services.Org.RemoveMember(r.Context(), org.ID, claims.UserID, targetUser.ID); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.renderOrgMemberList(w, r, org, claims.UserID, h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UpdateOrgMemberRole(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	targetUsername := chi.URLParam(r, "username")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	target, err := h.Services.User.GetByUsername(r.Context(), targetUsername)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	role := model.OrgRole(r.FormValue("role"))
	if role == model.OrgRoleOwner && !h.confirmOwnerGrant(w, r, org.ID, claims.UserID, confirmationFrom(r), orgPromoteFormError(target.ID)) {
		return
	}
	if err := h.Services.Org.UpdateMemberRole(r.Context(), org.ID, claims.UserID, target.ID, role); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		// Sent as a header: the promote dialog that asked is gone once the list is swapped.
		toast(w, "success", "Member role updated")
		h.renderOrgMemberList(w, r, org, claims.UserID, true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) UpdateOrgRepoDefaults(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	if err := h.Services.Org.UpdateRepoDefaults(
		r.Context(),
		org.ID,
		claims.UserID,
		r.FormValue("default_repo_visibility"),
		r.FormValue("default_branch_name"),
	); err != nil {
		orgSettingsFormError(w, r, orgRepoDefaultsFormError, err.Error())
		return
	}

	h.Services.AuditLog.Record(
		r.Context(), r,
		claims.UserID, claims.Username,
		model.AuditActionOrgDefaultsUpdate, model.AuditTargetOrg,
		org.ID, org.Name,
		map[string]any{
			"default_repo_visibility": r.FormValue("default_repo_visibility"),
			"default_branch_name":     r.FormValue("default_branch_name"),
		},
	)

	redirectAfterSave(w, r, "/orgs/"+orgName+"/settings#repo-defaults")
}

const (
	orgProfileFormError      = "#org-profile-form-error"
	orgRepoDefaultsFormError = "#org-repo-defaults-form-error"
)

// orgSettingsFormError shows a refused org settings save next to the form's fields.
func orgSettingsFormError(w http.ResponseWriter, r *http.Request, slot, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, slot, msg)
		return
	}
	writeError(w, http.StatusUnprocessableEntity, msg)
}

func (h *Handler) DeleteOrg(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	htmx := r.Header.Get("HX-Request") == "true"
	fail := func(status int, msg string) {
		if htmx {
			renderFormError(w, deleteOrgFormError, msg)
			return
		}
		writeError(w, status, msg)
	}
	if r.FormValue("confirm_name") != org.Name {
		fail(http.StatusUnprocessableEntity, "confirmation name does not match")
		return
	}
	if !h.confirmOwnerGrant(w, r, org.ID, claims.UserID, confirmationFrom(r), deleteOrgFormError) {
		return
	}

	if err := h.Services.Org.Delete(r.Context(), org.ID, claims.UserID); err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}

	// Record after delete: the org row is gone, so target_id refers to a no-longer-
	// existing row. That's intentional — the audit row still names what was deleted.
	h.Services.AuditLog.Record(
		r.Context(), r,
		claims.UserID, claims.Username,
		model.AuditActionOrgDelete, model.AuditTargetOrg,
		org.ID, org.Name, nil,
	)

	if htmx {
		w.Header().Set("HX-Redirect", "/organizations")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/organizations", http.StatusSeeOther)
}

const orgRenameFormError = "#org-rename-form-error"

// RenameOrg handles POST /api/orgs/{org}/rename, the settings page's Rename form.
func (h *Handler) RenameOrg(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	org, err := h.Services.Org.Get(r.Context(), chi.URLParam(r, "org"))
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	htmx := r.Header.Get("HX-Request") == "true"
	fail := func(status int, msg string) {
		if htmx {
			renderFormError(w, orgRenameFormError, msg)
			return
		}
		writeError(w, status, msg)
	}
	if !h.confirmOwnerGrant(w, r, org.ID, claims.UserID, confirmationFrom(r), orgRenameFormError) {
		return
	}
	oldName, newName := org.Name, r.FormValue("name")
	err = h.Services.Org.RenameOrg(r.Context(), org, claims.UserID, newName)
	switch {
	case err == nil:
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "only org owners can do this")
		return
	case errors.Is(err, service.ErrOrgNameTaken), errors.Is(err, service.ErrRepoSyncing), errors.Is(err, service.ErrOrgChanged):
		fail(http.StatusConflict, err.Error())
		return
	case errors.Is(err, service.ErrOrgNameUnchanged):
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrInvalidOrgName):
		fail(http.StatusUnprocessableEntity, invalidOrgNameMessage)
		return
	default:
		slog.Error("rename org failed", "org", oldName, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to rename organization")
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionOrgRename, model.AuditTargetOrg, org.ID, newName, map[string]any{"from": oldName, "to": newName})
	redirectAfterSave(w, r, "/orgs/"+newName+"/settings")
}

func (h *Handler) UpdateOrgProfile(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	if err := h.Services.Org.UpdateProfile(
		r.Context(),
		org.ID,
		claims.UserID,
		r.FormValue("display_name"),
		r.FormValue("description"),
		r.FormValue("website"),
		r.FormValue("location"),
		r.FormValue("contact_email"),
	); err != nil {
		orgSettingsFormError(w, r, orgProfileFormError, err.Error())
		return
	}

	h.Services.AuditLog.Record(
		r.Context(), r,
		claims.UserID, claims.Username,
		model.AuditActionOrgProfileUpdate, model.AuditTargetOrg,
		org.ID, org.Name, nil,
	)

	redirectAfterSave(w, r, "/orgs/"+orgName+"/settings")
}

func (h *Handler) TransferOrg(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	htmx := r.Header.Get("HX-Request") == "true"
	fail := func(status int, msg string) {
		if htmx {
			renderFormError(w, transferOrgFormError, msg)
			return
		}
		writeError(w, status, msg)
	}
	newOwner := r.FormValue("new_owner")
	if newOwner == "" {
		fail(http.StatusBadRequest, "new_owner is required")
		return
	}
	// An absent confirm_name is accepted so API callers that predate the dialog keep working.
	if cn := r.FormValue("confirm_name"); cn != "" && cn != org.Name {
		fail(http.StatusUnprocessableEntity, "confirmation name does not match")
		return
	}
	if !h.confirmOwnerGrant(w, r, org.ID, claims.UserID, confirmationFrom(r), transferOrgFormError) {
		return
	}

	if err := h.Services.Org.TransferOrg(r.Context(), org.ID, claims.UserID, newOwner); err != nil {
		fail(http.StatusUnprocessableEntity, "transfer failed")
		return
	}

	// The requester is now a member and can no longer open the settings page.
	if htmx {
		w.Header().Set("HX-Redirect", "/"+orgName)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/"+orgName, http.StatusSeeOther)
}

func (h *Handler) CreateOrgRepo(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createOrgRepoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		writeError(w, http.StatusNotFound, "org not found")
		return
	}

	private := org.DefaultRepoVisibility != "public"
	if req.Private != nil {
		private = *req.Private
	}
	repo, err := h.Services.Org.CreateRepo(r.Context(), org.ID, claims.UserID, req.Name, req.Description, private, service.RepoInitOptions{
		AddREADME: req.AddReadme,
		Gitignore: req.Gitignore,
		License:   req.License,
	})
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, service.ErrRepoNameTaken) || errors.Is(err, service.ErrRepoNameReserved):
		writeFieldError(w, http.StatusUnprocessableEntity, "name", err.Error())
		return
	case errors.Is(err, service.ErrInvalidRepoName):
		writeFieldError(w, http.StatusUnprocessableEntity, "name", invalidRepoNameMessage)
		return
	case errors.Is(err, service.ErrInvalidRepoPath):
		slog.Warn("create org repo: unsafe repository path", "org", orgName, "error", err)
		writeError(w, http.StatusUnprocessableEntity, unsafeRepoPathMessage)
		return
	case err != nil:
		slog.Error("failed to create org repo", "org", orgName, "error", err)
		writeError(w, http.StatusUnprocessableEntity, "failed to create repository")
		return
	}
	writeJSON(w, http.StatusCreated, repo)
}
