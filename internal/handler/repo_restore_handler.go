package handler

import (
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
)

func (h *Handler) RestoreRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, err := h.deletedRepo(r, owner, repoName)
	if err != nil {
		writeError(w, http.StatusNotFound, "repo not found")
		return
	}

	if err := h.Services.Repo.Restore(r.Context(), repo.ID, claims.UserID, claims.IsSuperadmin); err != nil {
		switch {
		// A deleted repo is visible only to those who may restore it.
		case strings.HasPrefix(err.Error(), "forbidden"):
			writeError(w, http.StatusNotFound, "repo not found")
		case errors.Is(err, service.ErrQuotaReached):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, service.ErrRepoNameTaken):
			writeError(w, http.StatusUnprocessableEntity, service.ErrRepoNameTaken.Error())
		default:
			slog.Error("restore repo", "repo_id", repo.ID, "error", err)
			writeError(w, http.StatusInternalServerError, "restore failed")
		}
		return
	}

	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoRestore, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"owner": repo.OwnerName})
	redirectAfterAction(w, r, adminReturn(r, "/"+owner+"/"+repoName))
}

// Deleted repositories can share a name; without repo_id the newest is meant.
func (h *Handler) deletedRepo(r *http.Request, owner, name string) (*model.Repository, error) {
	raw := r.FormValue("repo_id")
	if raw == "" {
		return h.Services.Repo.GetDeleted(r.Context(), owner, name)
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, err
	}
	repo, err := h.Services.Repo.GetDeletedByID(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if repo.OwnerName != owner || repo.Name != name {
		return nil, sql.ErrNoRows
	}
	return repo, nil
}
