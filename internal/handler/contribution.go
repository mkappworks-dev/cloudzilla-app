package handler

import (
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// refusedContribution answers a JSON or fragment request that a level or a ban refused.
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

// refusedForm answers a form's own address with the reason in place of the form.
func (h *Handler) refusedForm(w http.ResponseWriter, r *http.Request, repo *model.Repository, userID int64, action model.ContributionAction) bool {
	err := h.Services.Contribution.WouldRefuse(r.Context(), repo, userID, action)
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

// refusedSubmit asks before the form is checked, so nothing the form names is answered first.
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

// refusedByBan is for what no level covers. Call it once the thing was looked up as this user, so that a hidden one stays
// not found.
func (h *Handler) refusedByBan(w http.ResponseWriter, r *http.Request, repo *model.Repository, userID int64) bool {
	err := h.Services.Contribution.CheckBan(r.Context(), repo, userID)
	if err == nil || refusedContribution(w, err) {
		return err != nil
	}
	writeError(w, http.StatusInternalServerError, "internal server error")
	return true
}
