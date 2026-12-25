package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageCIEnvironment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
		h.forbiddenSettings(w, r, claims.IsSuperadmin)
		return
	}
	env, err := h.Services.CIEnvironment.Get(r.Context(), repo.ID, chi.URLParam(r, "env"))
	if err != nil {
		h.environmentError(w, r, "", err)
		return
	}
	secrets, err := h.environmentSecrets(r, repo, env)
	if err != nil {
		h.environmentError(w, r, "", err)
		return
	}
	h.render(w, r, pages.CIEnvironment(view.CIEnvironmentData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "settings", true),
		Repo:     *repo, Environment: *env, Secrets: secrets, Back: settingsBase(repo) + "#environments",
	}))
}
