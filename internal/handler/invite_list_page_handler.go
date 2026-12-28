package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// PageMakePrivate is the dialog that says what goes with the branch.
func (h *Handler) PageMakePrivate(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	viewer := viewerOf(r)
	if viewer == nil {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	plan, err := h.Services.InviteList.PlanPrivate(r.Context(), refs, repo, *viewer, r.URL.Query().Get("name"))
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	h.render(w, r, fragments.MakePrivate(view.MakePrivateData{Owner: repo.OwnerName, RepoName: repo.Name, Plan: *plan}))
}
