package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) FollowUser(w http.ResponseWriter, r *http.Request) {
	h.setFollow(w, r, h.Services.Follow.Follow)
}

func (h *Handler) UnfollowUser(w http.ResponseWriter, r *http.Request) {
	h.setFollow(w, r, h.Services.Follow.Unfollow)
}

func (h *Handler) setFollow(w http.ResponseWriter, r *http.Request, apply func(context.Context, int64, string) (*model.User, error)) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	_, err := apply(r.Context(), claims.UserID, chi.URLParam(r, "username"))
	switch {
	case errors.Is(err, service.ErrFollowUnknownUser):
		writeError(w, http.StatusNotFound, "user not found")
		return
	case errors.Is(err, service.ErrFollowSelf):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		slog.Error("follow: failed", "user_id", claims.UserID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
