package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func settingsBase(repo *model.Repository) string {
	return "/" + repo.OwnerName + "/" + repo.Name + "/settings"
}

func (h *Handler) environmentSecrets(r *http.Request, repo *model.Repository, env *model.CIEnvironment) (view.CISettings, error) {
	secrets, err := h.Services.CISecret.ListEnvironment(r.Context(), env.ID)
	return view.CISettings{
		Enabled: true, Secrets: secrets, HasKey: h.Services.CISecret.HasKey(), Environment: env.Name,
		Base: settingsBase(repo) + "/environments/" + env.Name,
	}, err
}

func (h *Handler) environmentError(w http.ResponseWriter, r *http.Request, slot string, err error) {
	switch {
	case errors.Is(err, service.ErrEnvironmentInput), errors.Is(err, service.ErrCISecretNoKey), errors.Is(err, service.ErrCISecretName),
		errors.Is(err, service.ErrCISecretValue), errors.Is(err, service.ErrCISecretLimit):
		renderFormError(w, slot, err.Error())
	case errors.Is(err, service.ErrEnvironmentForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, service.ErrEnvironmentNotFound), errors.Is(err, service.ErrCISecretNotFound):
		http.NotFound(w, r)
	default:
		slog.Error("settings: environment change failed", "path", r.URL.Path, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update the environment")
	}
}

func (h *Handler) CreateCIEnvironment(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	env, err := h.Services.CIEnvironment.Create(r.Context(), repo, userID, strings.TrimSpace(r.FormValue("name")))
	if err != nil {
		h.environmentError(w, r, "#environment-form-error", err)
		return
	}
	redirectAfterSave(w, r, settingsBase(repo)+"/environments/"+env.Name)
}

func patternField(r *http.Request, name string) []string {
	return strings.FieldsFunc(r.FormValue(name), func(c rune) bool { return c == '\n' || c == '\r' || c == ' ' || c == ',' })
}

func (h *Handler) UpdateCIEnvironment(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	const slot = "#environment-rules-error"
	wait, err := strconv.Atoi(strings.TrimSpace(r.FormValue("wait_minutes")))
	if err != nil {
		renderFormError(w, slot, "The wait timer is a whole number of minutes.")
		return
	}
	on := func(name string) bool { return r.FormValue(name) == "on" }
	name := chi.URLParam(r, "env")
	err = h.Services.CIEnvironment.Update(r.Context(), repo, userID, name, model.CIEnvironmentRules{
		WaitMinutes: wait, RequireReview: on("require_review"), BlockSelfApproval: on("block_self_approval"),
		AllowAdminBypass: on("allow_admin_bypass"), RestrictRefs: on("restrict_refs"),
		BranchPatterns: patternField(r, "branches"), TagPatterns: patternField(r, "tags"),
	}, patternField(r, "reviewers"))
	if err != nil {
		h.environmentError(w, r, slot, err)
		return
	}
	redirectAfterSave(w, r, settingsBase(repo)+"/environments/"+name)
}

func (h *Handler) DeleteCIEnvironment(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	if err := h.Services.CIEnvironment.Delete(r.Context(), repo, userID, chi.URLParam(r, "env")); err != nil {
		h.environmentError(w, r, "#environment-rules-error", err)
		return
	}
	redirectAfterSave(w, r, settingsBase(repo)+"#environments")
}

// The value is never sent back, not even on an error.
func (h *Handler) SaveCIEnvironmentSecret(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	err := h.Services.CIEnvironment.SaveSecret(r.Context(), repo, userID, chi.URLParam(r, "env"), r.FormValue("name"), r.FormValue("value"))
	if err != nil {
		h.environmentError(w, r, secretFormError, err)
		return
	}
	h.environmentSecretsCard(w, r, repo)
}

func (h *Handler) DeleteCIEnvironmentSecret(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	if err := h.Services.CIEnvironment.DeleteSecret(r.Context(), repo, userID, chi.URLParam(r, "env"), chi.URLParam(r, "name")); err != nil {
		h.environmentError(w, r, secretFormError, err)
		return
	}
	h.environmentSecretsCard(w, r, repo)
}

func (h *Handler) environmentSecretsCard(w http.ResponseWriter, r *http.Request, repo *model.Repository) {
	env, err := h.Services.CIEnvironment.Get(r.Context(), repo.ID, chi.URLParam(r, "env"))
	if err != nil {
		h.environmentError(w, r, secretFormError, err)
		return
	}
	card, err := h.environmentSecrets(r, repo, env)
	if err != nil {
		h.environmentError(w, r, secretFormError, err)
		return
	}
	h.render(w, r, fragments.CISecretsCard(card))
}
