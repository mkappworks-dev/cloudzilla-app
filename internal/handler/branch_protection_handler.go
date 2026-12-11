package handler

import (
	"errors"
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

func (h *Handler) ListBranchProtections(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	rules, err := h.Services.BranchProtection.List(r.Context(), repo.ID)
	if err != nil {
		http.Error(w, "failed to list branch protections", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (h *Handler) CreateBranchProtection(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	pattern := strings.TrimSpace(r.FormValue("pattern"))
	if pattern == "" {
		http.Error(w, "pattern is required", http.StatusBadRequest)
		return
	}

	requireReviewCount, _ := strconv.Atoi(r.FormValue("require_review_count")) // defaults to 0 (disabled) on invalid input
	if requireReviewCount < 0 {
		requireReviewCount = 0
	}
	blockForcePush := r.FormValue("block_force_push") == "true"

	var statusChecks model.StringSlice
	if raw := strings.TrimSpace(r.FormValue("require_status_checks")); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			if c = strings.TrimSpace(c); c != "" {
				statusChecks = append(statusChecks, c)
			}
		}
	}

	bp := &model.BranchProtection{
		RepoID:              repo.ID,
		Pattern:             pattern,
		RequireReviewCount:  requireReviewCount,
		RequireStatusChecks: statusChecks,
		BlockForcePush:      blockForcePush,
		RequirePullRequest:  r.FormValue("require_pull_request") == "true",
		// On unless the request turns it off, so a rule made without the field still protects reviews.
		IgnoreStaleApprovals: formFlag(r, "ignore_stale_approvals", true),
	}
	if err := h.Services.BranchProtection.Create(r.Context(), bp); err != nil {
		if errors.Is(err, service.ErrInvalidPattern) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "failed to create branch protection")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		rules, _ := h.Services.BranchProtection.List(r.Context(), repo.ID)
		h.render(w, r, fragments.BranchProtections(view.BranchProtectionsFragData{
			Owner:     owner,
			RepoName:  repoName,
			RepoID:    repo.ID,
			Rules:     rules,
			CanManage: true,
		}))
		return
	}
	writeJSON(w, http.StatusCreated, bp)
}

func (h *Handler) UpdateBranchProtection(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	requireReviewCount, _ := strconv.Atoi(r.FormValue("require_review_count")) // defaults to 0 (disabled) on invalid input
	if requireReviewCount < 0 {
		requireReviewCount = 0
	}
	blockForcePush := r.FormValue("block_force_push") == "true"

	var statusChecks model.StringSlice
	if raw := strings.TrimSpace(r.FormValue("require_status_checks")); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			if c = strings.TrimSpace(c); c != "" {
				statusChecks = append(statusChecks, c)
			}
		}
	}

	existing, err := h.Services.BranchProtection.Get(r.Context(), id, repo.ID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "failed to update branch protection")
		return
	}
	existing.RequireReviewCount = requireReviewCount
	existing.RequireStatusChecks = statusChecks
	existing.BlockForcePush = blockForcePush
	existing.RequirePullRequest = r.FormValue("require_pull_request") == "true"
	existing.IgnoreStaleApprovals = formFlag(r, "ignore_stale_approvals", existing.IgnoreStaleApprovals)
	if err := h.Services.BranchProtection.Update(r.Context(), repo.ID, existing); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "failed to update branch protection")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		rules, _ := h.Services.BranchProtection.List(r.Context(), repo.ID)
		h.render(w, r, fragments.BranchProtections(view.BranchProtectionsFragData{
			Owner:     owner,
			RepoName:  repoName,
			RepoID:    repo.ID,
			Rules:     rules,
			CanManage: true,
		}))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteBranchProtection(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := h.Services.BranchProtection.Delete(r.Context(), id, repo.ID); err != nil {
		http.Error(w, "failed to delete branch protection", http.StatusInternalServerError)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		rules, _ := h.Services.BranchProtection.List(r.Context(), repo.ID)
		h.render(w, r, fragments.BranchProtections(view.BranchProtectionsFragData{
			Owner:     owner,
			RepoName:  repoName,
			RepoID:    repo.ID,
			Rules:     rules,
			CanManage: true,
		}))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// formFlag reads a checkbox that follows a hidden "false" input of the same name, so the last value wins; a request
// without the field gets def.
func formFlag(r *http.Request, name string, def bool) bool {
	vs := r.Form[name]
	if len(vs) == 0 {
		return def
	}
	return vs[len(vs)-1] == "true"
}
