package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func refusedContribution(w http.ResponseWriter, err error) bool {
	msg := service.ContributionRefusal(err)
	if msg == "" {
		return false
	}
	writeError(w, http.StatusForbidden, msg)
	return true
}

var contributionForms = map[model.ContributionAction]struct{ title, tab, list, label string }{
	model.ContributePulls:       {"New pull request", "pull_requests", "pulls", "Pull requests"},
	model.ContributeIssues:      {"New issue", "issues", "issues", "Issues"},
	model.ContributeDiscussions: {"New discussion", "discussions", "discussions", "Discussions"},
}

func (h *Handler) refusedForm(w http.ResponseWriter, r *http.Request, repo *model.Repository, userID int64, action model.ContributionAction) bool {
	err := h.Services.Contribution.WouldRefuse(r.Context(), repo, &userID, action)
	if err == nil {
		return false
	}
	msg := service.ContributionRefusal(err)
	if msg == "" {
		h.ServerError(w, r)
		return true
	}
	form := contributionForms[action]
	canManage := h.Services.Repo.WouldManage(r.Context(), repo, userID)
	w.WriteHeader(http.StatusForbidden)
	h.render(w, r, pages.ContributionRefused(view.ContributionRefusedData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, form.tab, canManage),
		Owner:    repo.OwnerName, RepoName: repo.Name, Title: form.title, Message: msg,
		ListURL: "/" + repo.OwnerName + "/" + repo.Name + "/" + form.list, ListLabel: form.label,
	}))
	return true
}

func (h *Handler) refusedSubmit(w http.ResponseWriter, r *http.Request, repo *model.Repository, userID int64, action model.ContributionAction, renderErr func(msg string)) bool {
	err := h.Services.Contribution.Check(r.Context(), repo, userID, action)
	if err == nil {
		return false
	}
	if msg := service.ContributionRefusal(err); msg != "" {
		w.WriteHeader(http.StatusForbidden)
		renderErr(msg)
		return true
	}
	h.ServerError(w, r)
	return true
}

func (h *Handler) refusedByBan(w http.ResponseWriter, r *http.Request, repo *model.Repository, userID int64) bool {
	err := h.Services.Contribution.CheckBan(r.Context(), repo, userID)
	if err == nil || refusedContribution(w, err) {
		return err != nil
	}
	writeError(w, http.StatusInternalServerError, "internal server error")
	return true
}

var creating = []model.ContributionAction{model.ContributePulls, model.ContributeIssues, model.ContributeDiscussions}

func (h *Handler) refusals(ctx context.Context, repo *model.Repository, viewerID *int64, signInTo string) map[model.ContributionAction]components.ContributionNotice {
	out := map[model.ContributionAction]components.ContributionNotice{}
	for _, a := range creating {
		if err := h.Services.Contribution.WouldRefuse(ctx, repo, viewerID, a); err != nil {
			out[a] = contributionNotice(err, viewerID, signInTo)
		}
	}
	return out
}

func (h *Handler) commentNotice(r *http.Request, repo *model.Repository, on model.CommentSubject) components.ContributionNotice {
	return h.commentNoticeFor(r.Context(), repo, viewerIDOf(r), on, r.URL.Path)
}

func (h *Handler) commentNoticeFor(ctx context.Context, repo *model.Repository, viewerID int64, on model.CommentSubject, signInTo string) components.ContributionNotice {
	var viewer *int64
	if viewerID != 0 {
		viewer = &viewerID
	}
	err := h.Services.Contribution.WouldRefuseComment(ctx, repo, viewer, on)
	if err == nil {
		return components.ContributionNotice{}
	}
	return contributionNotice(err, viewer, signInTo)
}

func contributionNotice(err error, viewerID *int64, signInTo string) components.ContributionNotice {
	n := components.ContributionNotice{Message: service.ContributionRefusal(err), Banned: errors.Is(err, service.ErrBanned)}
	if n.Message == "" {
		n.Message = "Couldn't check whether you can contribute. Reload the page to try again."
		return n
	}
	if viewerID == nil {
		n.SignInURL = view.WithNext("/login", signInTo)
	}
	return n
}
