package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type fileViewRequest struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}

// MarkFileViewed records the blob the page rendered as viewed. Any signed-in reader may call it, in any pull request
// state and on archived repositories and mirrors: it changes nothing in the repository.
func (h *Handler) MarkFileViewed(w http.ResponseWriter, r *http.Request) {
	h.setFileViewed(w, r, true)
}

func (h *Handler) UnmarkFileViewed(w http.ResponseWriter, r *http.Request) {
	h.setFileViewed(w, r, false)
}

func (h *Handler) setFileViewed(w http.ResponseWriter, r *http.Request, viewed bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	var req fileViewRequest
	if isFormEncoded(r) || r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		req = fileViewRequest{Path: r.FormValue("path"), Blob: r.FormValue("blob")}
	} else if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	if viewed {
		err = h.Services.PullFileView.Mark(r.Context(), owner, repoName, number, claims.UserID, req.Path, req.Blob)
	} else {
		err = h.Services.PullFileView.Unmark(r.Context(), owner, repoName, number, claims.UserID, req.Path)
	}
	switch {
	case errors.Is(err, service.ErrInvalidBlob):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		slog.Warn("set file viewed failed", "owner", owner, "repo", repoName, "pull_number", number, "viewed", viewed, "error", err)
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": req.Path, "blob": req.Blob, "viewed": viewed})
}
