package handler

import (
	"context"
	"database/sql"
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

func (h *Handler) ListTagProtections(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	rules, err := h.Services.TagProtection.List(r.Context(), repo.ID)
	if err != nil {
		repoRuleFailed(w, "list tag rules", repo.ID, err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (h *Handler) CreateTagProtection(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	tp := &model.TagProtection{
		RepoID: repo.ID, CreateAllowances: []model.BranchAllowance{}, MoveAllowances: []model.BranchAllowance{},
	}
	if !h.saveTagProtection(w, r, repo, claims, tp, h.Services.TagProtection.Create, model.AuditActionTagProtectionCreate) {
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		h.renderTagProtections(w, r, repo)
		return
	}
	writeJSON(w, http.StatusCreated, tp)
}

func (h *Handler) UpdateTagProtection(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	tp, ok := h.tagProtectionFromPath(w, r, repo)
	if !ok {
		return
	}
	if !h.saveTagProtection(w, r, repo, claims, tp, h.Services.TagProtection.Update, model.AuditActionTagProtectionUpdate) {
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		h.renderTagProtections(w, r, repo)
		return
	}
	writeJSON(w, http.StatusOK, tp)
}

func (h *Handler) DeleteTagProtection(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	tp, ok := h.tagProtectionFromPath(w, r, repo)
	if !ok {
		return
	}
	if err := h.Services.TagProtection.Delete(r.Context(), tp.ID, repo.ID); err != nil {
		repoRuleFailed(w, "delete tag rules", repo.ID, err)
		return
	}
	h.auditRules(r, repo, claims, model.AuditActionTagProtectionDelete, map[string]any{"rule": tp.Pattern})
	if r.Header.Get("HX-Request") == "true" {
		h.renderTagProtections(w, r, repo)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) repoForRules(w http.ResponseWriter, r *http.Request) (*model.Repository, middleware.Claims, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, middleware.Claims{}, false
	}
	repo, ok := h.manageableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	return repo, claims, ok
}

func (h *Handler) tagProtectionFromPath(w http.ResponseWriter, r *http.Request, repo *model.Repository) (*model.TagProtection, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return nil, false
	}
	tp, err := h.Services.TagProtection.Get(r.Context(), id, repo.ID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "tag rule not found")
		return nil, false
	}
	if err != nil {
		repoRuleFailed(w, "load tag rules", repo.ID, err)
		return nil, false
	}
	return tp, true
}

// A field the request leaves out keeps what tp holds.
func (h *Handler) saveTagProtection(w http.ResponseWriter, r *http.Request, repo *model.Repository, claims middleware.Claims,
	tp *model.TagProtection, save func(context.Context, *model.TagProtection) error, action string) bool {
	refuse := func(msg string) bool {
		refuseRefForm(w, r, "#"+view.TagRuleDialogID(tp.ID)+"-error", http.StatusUnprocessableEntity, msg)
		return false
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return false
	}
	if _, sent := r.Form["pattern"]; sent {
		tp.Pattern = strings.TrimSpace(r.FormValue("pattern"))
	}
	if tp.Pattern == "" {
		return refuse("pattern is required")
	}
	tp.RestrictCreation = formFlag(r, "restrict_creation", tp.RestrictCreation)
	tp.AllowWorkflows = formFlag(r, "allow_workflows", tp.AllowWorkflows)
	tp.AllowAdminBypass = formFlag(r, "allow_admin_bypass", tp.AllowAdminBypass)
	for _, f := range []struct {
		field string
		into  *[]model.BranchAllowance
	}{{"create_allowlist", &tp.CreateAllowances}, {"move_allowlist", &tp.MoveAllowances}} {
		list, sent, err := h.formAllowances(r, repo, f.field)
		if errors.Is(err, service.ErrUnknownAllowee) {
			return refuse(err.Error())
		}
		if err != nil {
			repoRuleFailed(w, "resolve people", repo.ID, err)
			return false
		}
		if sent {
			*f.into = list
		}
	}
	// The form sends allow_move=false for "Nobody", with whatever its hidden list still holds.
	if !formFlag(r, "allow_move", true) {
		tp.MoveAllowances = []model.BranchAllowance{}
	}
	err := save(r.Context(), tp)
	if errors.Is(err, service.ErrInvalidTagPattern) || errors.Is(err, service.ErrTagPatternTaken) {
		return refuse(err.Error())
	}
	if err != nil {
		repoRuleFailed(w, "save tag rules", repo.ID, err)
		return false
	}
	h.auditRules(r, repo, claims, action, map[string]any{
		"rule": tp.Pattern, "restrict_creation": tp.RestrictCreation, "allow_workflows": tp.AllowWorkflows,
		"allow_admin_bypass": tp.AllowAdminBypass, "create": allowanceNames(tp.CreateAllowances), "move": allowanceNames(tp.MoveAllowances),
	})
	return true
}

func repoRuleFailed(w http.ResponseWriter, what string, repoID int64, err error) {
	slog.Error("repository rules: "+what, "repo_id", repoID, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func allowanceNames(list []model.BranchAllowance) []string {
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name
	}
	return names
}

// The change is already made, so a failed write is only logged.
func (h *Handler) auditRules(r *http.Request, repo *model.Repository, claims middleware.Claims, action string, meta map[string]any) {
	if err := h.Services.AuditLog.RecordNow(r.Context(), r, claims.UserID, claims.Username, action,
		model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, meta); err != nil {
		slog.Error("audit repository rules", "action", action, "repo_id", repo.ID, "error", err)
	}
}

func (h *Handler) renderTagProtections(w http.ResponseWriter, r *http.Request, repo *model.Repository) {
	rules, err := h.Services.TagProtection.List(r.Context(), repo.ID)
	if err != nil {
		repoRuleFailed(w, "list tag rules", repo.ID, err)
		return
	}
	h.render(w, r, fragments.TagProtections(view.TagProtectionsFragData{Owner: repo.OwnerName, RepoName: repo.Name, Rules: rules}))
}
