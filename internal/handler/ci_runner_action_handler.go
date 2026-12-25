package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) RunnerAction(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.jobTokenAuth(w, r)
	if !ok {
		return
	}
	index, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid action index")
		return
	}
	liftDeadlines(w)
	body, err := h.Services.CIRunner.ActionArchive(r.Context(), tok, index)
	var refused *service.SourceError
	switch {
	case errors.Is(err, service.ErrActionNotFound):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.As(err, &refused):
		writeError(w, http.StatusForbidden, refused.Error())
		return
	case err != nil:
		slog.Error("ci action download failed", "job", tok.JobID, "index", index, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer func() { _ = body.Close() }()
	w.Header().Set("Content-Type", "application/gzip")
	if _, err := io.Copy(w, body); err != nil {
		slog.Warn("action download cut short", "job", tok.JobID, "index", index, "error", err)
	}
}
