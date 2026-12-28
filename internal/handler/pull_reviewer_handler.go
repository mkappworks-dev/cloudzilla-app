package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) AddPullReviewer(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	authRepo, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	if team := r.FormValue("team"); team != "" {
		if err := h.Services.PullReview.RequestTeams(r.Context(), owner, repoName, number, claims.UserID, claims.Username, []string{team}); err != nil {
			h.writeTeamReviewError(w, "add", owner, repoName, number, team, err)
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			toast(w, "success", "Review requested")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	username := r.FormValue("username")
	if username == "" {
		writeError(w, http.StatusBadRequest, "username or team required")
		return
	}

	users, err := h.Services.User.GetManyByUsernames(r.Context(), []string{username})
	if err != nil {
		slog.Error("add pull reviewer: user lookup failed",
			"owner", owner, "repo", repoName, "pull_number", number, "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if len(users) == 0 {
		writeError(w, http.StatusBadRequest, "unknown user")
		return
	}
	user := users[0]
	// A crafted POST must not pull accounts that can't read the repo into the PR.
	if !h.Services.Repo.CanRead(r.Context(), authRepo, &user.ID) {
		writeError(w, http.StatusForbidden, "user cannot access repo")
		return
	}

	if err := h.Services.PullReview.RequestReviewers(r.Context(), owner, repoName, number, claims.UserID, claims.Username, []model.User{user}); err != nil {
		if errors.Is(err, service.ErrPullNotInvited) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("add pull reviewer: request review failed",
			"owner", owner, "repo", repoName, "pull_number", number, "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		toast(w, "success", "Review requested")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) RemovePullReviewer(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if _, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID); !ok {
		return
	}

	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	if team := r.URL.Query().Get("team"); team != "" {
		if err := h.Services.PullReview.WithdrawTeam(r.Context(), owner, repoName, number, team); err != nil {
			h.writeTeamReviewError(w, "remove", owner, repoName, number, team, err)
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			toast(w, "success", "Review request withdrawn")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	username := r.URL.Query().Get("username")
	if username == "" {
		writeError(w, http.StatusBadRequest, "username or team required")
		return
	}
	users, err := h.Services.User.GetManyByUsernames(r.Context(), []string{username})
	if err != nil {
		slog.Error("remove pull reviewer: user lookup failed",
			"owner", owner, "repo", repoName, "pull_number", number, "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if len(users) == 0 {
		writeError(w, http.StatusBadRequest, "unknown user")
		return
	}

	if err := h.Services.PullReview.WithdrawReviewer(r.Context(), owner, repoName, number, users[0]); err != nil {
		slog.Error("remove pull reviewer: withdraw failed",
			"owner", owner, "repo", repoName, "pull_number", number, "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		toast(w, "success", "Review request withdrawn")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) writeTeamReviewError(w http.ResponseWriter, op, owner, repoName string, number int, team string, err error) {
	if errors.Is(err, service.ErrTeamNotRequestable) || errors.Is(err, service.ErrPullNotInvited) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	slog.Error(op+" pull reviewer team failed",
		"owner", owner, "repo", repoName, "pull_number", number, "team", team, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}
