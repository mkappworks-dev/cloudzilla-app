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
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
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
	followee, err := apply(r.Context(), claims.UserID, chi.URLParam(r, "username"))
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
	if r.Header.Get("HX-Request") != "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	following, err := h.Services.Follow.IsFollowing(r.Context(), claims.UserID, followee.ID)
	if err != nil {
		slog.Error("follow: failed to read the follow back", "user_id", claims.UserID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	theirs, err := h.Services.Follow.Counts(r.Context(), followee.ID)
	if err != nil {
		slog.Error("follow: failed to count followers", "user_id", followee.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	mine, err := h.Services.Follow.Counts(r.Context(), claims.UserID)
	if err != nil {
		slog.Error("follow: failed to count following", "user_id", claims.UserID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.render(w, r, fragments.FollowSwap(view.FollowSwapData{
		Button:            view.FollowButtonData{Username: followee.Username, Following: following, LoggedIn: true},
		FolloweeFollowers: theirs.Followers,
		Follower:          claims.Username,
		FollowerFollowing: mine.Following,
	}))
}
