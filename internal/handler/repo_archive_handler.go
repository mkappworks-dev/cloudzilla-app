package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const (
	archiveFormError    = "#archive-form-error"
	deleteRepoFormError = "#delete-repo-form-error"
)

// An HTMX dialog names its error slot, where a toast would sit behind the backdrop.
func confirmRepoName(w http.ResponseWriter, r *http.Request, repoName, slot string) bool {
	if r.FormValue("confirm_name") == repoName {
		return true
	}
	const msg = "type the repository name to confirm"
	if slot != "" && r.Header.Get("HX-Request") == "true" {
		adminmode.Refuse(r.Context(), http.StatusUnprocessableEntity)
		renderFormError(w, slot, msg)
	} else {
		writeError(w, http.StatusUnprocessableEntity, msg)
	}
	return false
}

func (h *Handler) ArchiveRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if !h.Services.Repo.IsOwner(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "only the repo owner can archive this repository")
		return
	}
	if !confirmRepoName(w, r, repo.Name, archiveFormError) {
		return
	}
	if err := h.Services.Repo.Archive(r.Context(), repo.ID, claims.UserID); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "only the repo owner can archive this repository")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to archive repository")
		}
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoArchive, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"owner": repo.OwnerName})
	w.Header().Set("HX-Redirect", adminReturn(r, "/"+owner+"/"+repoName+"/settings"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UnarchiveRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if err := h.Services.Repo.Unarchive(r.Context(), repo.ID, claims.UserID); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "only the repo owner can unarchive this repository")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to unarchive repository")
		}
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoUnarchive, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"owner": repo.OwnerName})
	w.Header().Set("HX-Redirect", adminReturn(r, "/"+owner+"/"+repoName+"/settings"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if !h.Services.Repo.IsOwner(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "only the repo owner can delete this repository")
		return
	}
	if !confirmRepoName(w, r, repo.Name, deleteRepoFormError) {
		return
	}
	if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), deleteRepoFormError) {
		return
	}
	if err := h.Services.Repo.Delete(r.Context(), repo.ID, claims.UserID); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "only the repo owner can delete this repository")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to delete repository")
		}
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoDelete, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"owner": repo.OwnerName})
	redirectAfterAction(w, r, adminReturn(r, "/"+owner))
}

func (h *Handler) SetRepoTemplate(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	isTemplate := r.FormValue("is_template") == "true" || r.FormValue("is_template") == "on"
	if err := h.Services.Repo.SetTemplate(r.Context(), repo.ID, claims.UserID, isTemplate); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "only the repo owner can change template status")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to update template status")
		}
		return
	}
	w.Header().Set("HX-Redirect", "/"+owner+"/"+repoName+"/settings")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) CreateFromTemplate(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	var templateRepoID int64
	if v := r.FormValue("template_repo_id"); v != "" {
		if id, err := parseInt64(v); err == nil {
			templateRepoID = id
		}
	}
	newName := r.FormValue("name")
	description := r.FormValue("description")
	if templateRepoID == 0 || newName == "" {
		writeError(w, http.StatusBadRequest, "template_repo_id and name are required")
		return
	}
	repo, err := h.Services.Repo.CreateFromTemplate(r.Context(), templateRepoID, claims.UserID, claims.Username, newName, description)
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, service.ErrTemplateNotFound):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, service.ErrNotTemplate), errors.Is(err, service.ErrTemplateArchived),
		errors.Is(err, service.ErrRepoNameTaken), errors.Is(err, service.ErrRepoNameReserved):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrInvalidRepoName):
		writeError(w, http.StatusUnprocessableEntity, invalidRepoNameMessage)
		return
	case errors.Is(err, service.ErrInvalidRepoPath):
		slog.Warn("create repo from template: unsafe repository path", "template_repo_id", templateRepoID, "error", err)
		writeError(w, http.StatusUnprocessableEntity, unsafeRepoPathMessage)
		return
	case errors.Is(err, service.ErrUserRenamed):
		writeError(w, http.StatusConflict, accountRenamedMessage)
		return
	case err != nil:
		slog.Error("create repo from template failed", "template_repo_id", templateRepoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create repository")
		return
	}
	http.Redirect(w, r, "/"+repo.OwnerName+"/"+repo.Name, http.StatusSeeOther)
}

func parseInt64(s string) (int64, error) {
	var v int64
	_, err := fmt.Sscanf(s, "%d", &v)
	return v, err
}
