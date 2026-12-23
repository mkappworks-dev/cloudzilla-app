package handler

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// Like MarkFileViewed, these are open to any signed-in reader in any state: they change nothing in the repository.

func (h *Handler) VisitPull(w http.ResponseWriter, r *http.Request) {
	h.markPullRead(w, r, h.Services.PullRead.Visit)
}

func (h *Handler) SeeConversation(w http.ResponseWriter, r *http.Request) {
	h.seeConversation(w, r, "commentID", h.Services.PullRead.SeeComments)
}

func (h *Handler) SeeReviewThread(w http.ResponseWriter, r *http.Request) {
	h.seeConversation(w, r, "id", h.Services.PullRead.SeeThread)
}

func (h *Handler) seeConversation(w http.ResponseWriter, r *http.Request, param string,
	see func(ctx context.Context, owner, repoName string, number int, userID, id int64, upTo time.Time) error) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}
	h.markPullRead(w, r, func(ctx context.Context, owner, repoName string, number int, userID int64, at time.Time) error {
		return see(ctx, owner, repoName, number, userID, id, at)
	})
}

func (h *Handler) markPullRead(w http.ResponseWriter, r *http.Request,
	mark func(ctx context.Context, owner, repoName string, number int, userID int64, at time.Time) error) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	micros, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
	if err != nil || micros <= 0 || micros > time.Now().Add(24*time.Hour).UnixMicro() {
		writeError(w, http.StatusBadRequest, "at must be a time in microseconds")
		return
	}
	err = mark(r.Context(), owner, repoName, number, claims.UserID, time.UnixMicro(micros))
	if errors.Is(err, service.ErrConversationNotFound) || errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		slog.Error("mark pull read failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
