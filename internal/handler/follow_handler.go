package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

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

func (h *Handler) setFollow(w http.ResponseWriter, r *http.Request, apply func(context.Context, int64, string) (model.FollowResult, error)) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	res, err := apply(r.Context(), claims.UserID, chi.URLParam(r, "username"))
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
	profile := profileInCurrentURL(r)
	h.render(w, r, fragments.FollowSwap(view.FollowSwapData{
		Button:            view.FollowButtonData{Username: res.Followee, Following: res.Following, LoggedIn: true},
		FolloweeFollowers: res.FolloweeFollowers,
		Follower:          claims.Username,
		FollowerFollowing: res.FollowerFollowing,
		OnFolloweeProfile: strings.EqualFold(profile, res.Followee),
		OnFollowerProfile: strings.EqualFold(profile, claims.Username),
	}))
}

// profileInCurrentURL is the username of the profile page the HTMX request came from, or "" for any other page.
func profileInCurrentURL(r *http.Request) string {
	u, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if err != nil {
		return ""
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" || strings.Contains(name, "/") {
		return ""
	}
	return name
}
