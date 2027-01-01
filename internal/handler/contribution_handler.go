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
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

const (
	contributionLevelsFormError   = "#contribution-levels-form-error"
	contributionApprovedFormError = "#contribution-approved-form-error"
	contributionBansFormError     = "#contribution-bans-form-error"
)

func (h *Handler) contributionSettings(ctx context.Context, repo *model.Repository) (view.ContributionSettings, error) {
	levels, err := h.Services.Contribution.Levels(ctx, repo.ID)
	if err != nil {
		return view.ContributionSettings{}, err
	}
	approved, err := h.Services.Contribution.Approved(ctx, repo.ID)
	if err != nil {
		return view.ContributionSettings{}, err
	}
	bans, err := h.Services.Contribution.Bans(ctx, repo.ID)
	if err != nil {
		return view.ContributionSettings{}, err
	}
	requests, waiting, err := h.Services.Deletion.WaitingRequests(ctx, repo)
	if err != nil {
		return view.ContributionSettings{}, err
	}
	return view.ContributionSettings{Requests: requests, Waiting: waiting, Owner: repo.OwnerName, RepoName: repo.Name, Levels: levels, Approved: approved, Bans: bans, Private: repo.Private, InOrg: repo.OrgID != 0}, nil
}

func (h *Handler) changeContributions(w http.ResponseWriter, r *http.Request, errorSlot string, change func(repo *model.Repository, userID int64, username string) error) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	err := change(repo, claims.UserID, claims.Username)
	var problem service.ContributionProblem
	switch {
	case err == nil:
		redirectToRepoSettings(w, r, owner, repoName)
	case errors.Is(err, service.ErrForbidden):
		settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
	case errors.As(err, &problem) && errorSlot != "" && r.Header.Get("HX-Request") == "true":
		renderFormError(w, errorSlot, problem.Error())
	case errors.As(err, &problem):
		settingsError(w, r, http.StatusUnprocessableEntity, problem.Error())
	default:
		slog.Error("settings: contributions not changed", "owner", owner, "repo", repoName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update settings")
	}
}

func (h *Handler) UpdateContributionLevels(w http.ResponseWriter, r *http.Request) {
	h.changeContributions(w, r, contributionLevelsFormError, func(repo *model.Repository, userID int64, username string) error {
		level := func(a model.ContributionAction) model.ContributionLevel {
			return model.ContributionLevel(r.PostFormValue(string(a)))
		}
		if !h.Services.Repo.CanManage(r.Context(), repo, userID) {
			return service.ErrForbidden
		}
		asks := r.PostFormValue("deletion_requests")
		if asks != "on" && asks != "off" {
			return service.ContributionProblem("Choose who can do each of these.")
		}
		err := h.Services.Contribution.UpdateLevels(r.Context(), repo, userID, username, model.ContributionLevels{
			PullRequests: level(model.ContributePulls), Issues: level(model.ContributeIssues),
			Discussions: level(model.ContributeDiscussions), Comments: level(model.ContributeComments),
			DeletionRequests: asks == "on",
		})
		if errors.Is(err, service.ErrInvalidContributionLevel) {
			return service.ContributionProblem("Choose who can do each of these.")
		}
		return err
	})
}

func (h *Handler) ApproveContributor(w http.ResponseWriter, r *http.Request) {
	h.changeContributions(w, r, contributionApprovedFormError, func(repo *model.Repository, userID int64, username string) error {
		return h.Services.Contribution.Approve(r.Context(), repo, userID, username, r.PostFormValue("name"))
	})
}

func (h *Handler) RemoveApprovedContributor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		settingsError(w, r, http.StatusNotFound, "not found")
		return
	}
	h.changeContributions(w, r, "", func(repo *model.Repository, userID int64, username string) error {
		return h.Services.Contribution.RemoveApproved(r.Context(), repo, userID, username, id)
	})
}

func (h *Handler) BanContributor(w http.ResponseWriter, r *http.Request) {
	h.changeContributions(w, r, contributionBansFormError, func(repo *model.Repository, userID int64, username string) error {
		added, err := h.Services.Contribution.Ban(r.Context(), repo, userID, username, r.PostFormValue("username"), r.PostFormValue("remove_collaborator") == "1")
		if err == nil && !added {
			return service.ContributionProblem("They are banned already.")
		}
		return err
	})
}

func (h *Handler) UnbanContributor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		settingsError(w, r, http.StatusNotFound, "not found")
		return
	}
	h.changeContributions(w, r, "", func(repo *model.Repository, userID int64, username string) error {
		return h.Services.Contribution.Unban(r.Context(), repo, userID, username, id)
	})
}
