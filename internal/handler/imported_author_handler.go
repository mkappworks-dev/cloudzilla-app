package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func (h *Handler) ClaimImportedName(w http.ResponseWriter, r *http.Request) {
	h.changeImportedName(w, r, h.Services.ImportedAuthor.Claim, model.AuditActionImportedNameClaim)
}

func (h *Handler) DismissImportedName(w http.ResponseWriter, r *http.Request) {
	h.changeImportedName(w, r, h.Services.ImportedAuthor.Dismiss, "")
}

func (h *Handler) UndoImportedName(w http.ResponseWriter, r *http.Request) {
	h.changeImportedName(w, r, h.Services.ImportedAuthor.Undo, model.AuditActionImportedNameUndo)
}

func (h *Handler) changeImportedName(w http.ResponseWriter, r *http.Request, change func(context.Context, int64, int64) (model.ImportedAuthor, error), action string) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		settingsError(w, r, http.StatusNotFound, "not found")
		return
	}
	who, err := change(r.Context(), claims.UserID, id)
	if errors.Is(err, service.ErrImportedNameNotOffered) {
		settingsError(w, r, http.StatusNotFound, "That name isn't offered to you any more.")
		return
	}
	if err != nil {
		slog.Error("change imported name", "user_id", claims.UserID, "imported_author_id", id, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "Couldn't save that. Please try again.")
		return
	}
	if action != "" {
		h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, action, model.AuditTargetRepo, who.RepoID, who.Repository,
			map[string]any{"name": who.Name()})
	}
	redirectAfterSave(w, r, "/settings#imported")
}

// withOfferedNames marks the outside authors of a repository's pages that the viewer could claim.
func (h *Handler) withOfferedNames(r *http.Request, repoID int64) *http.Request {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		return r
	}
	names, err := h.Services.ImportedAuthor.OfferedNames(r.Context(), repoID, claims.UserID)
	if err != nil {
		slog.Warn("list offered names", "repo_id", repoID, "user_id", claims.UserID, "error", err)
		return r
	}
	return r.WithContext(components.WithOfferedNames(r.Context(), names))
}
